#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
work_dir=$(mktemp -d "${TMPDIR:-/tmp}/pennyos-kind-XXXXXXXX")
cluster=$(printf '%s' "${work_dir##*/}" | tr '[:upper:]' '[:lower:]')
image="pennyos-api:$cluster"
namespace=pennyos-smoke
forward_pids=()
export KUBECONFIG="$work_dir/kubeconfig"
export KIND_EXPERIMENTAL_PROVIDER=docker

cleanup() {
  local result=$?
  if (( result != 0 )); then
    if [[ -s "$KUBECONFIG" ]]; then
      kubectl --request-timeout=5s get pods -A -o wide || true
      kubectl --request-timeout=5s -n "$namespace" get events --sort-by=.lastTimestamp || true
    fi
    for log in "$work_dir"/*.forward.log; do
      if [[ -f "$log" ]]; then cat "$log"; fi
    done
  fi
  if (( ${#forward_pids[@]} > 0 )); then
    kill "${forward_pids[@]}" 2>/dev/null || true
    wait "${forward_pids[@]}" 2>/dev/null || true
  fi
  kind delete cluster --name "$cluster" --kubeconfig "$KUBECONFIG" || result=1
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf "$work_dir"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

start_forward() {
  local target=$1 port=$2 target_namespace=$3 log=$4 attempt pid
  kubectl -n "$target_namespace" port-forward --address=127.0.0.1 "$target" ":$port" > "$log" 2>&1 &
  pid=$!
  forward_pids+=("$pid")
  for ((attempt = 0; attempt < 40; attempt++)); do
    forward_address=$(sed -nE 's/^Forwarding from (127\.0\.0\.1:[0-9]+) -> [0-9]+$/\1/p' "$log")
    if [[ -n "$forward_address" ]]; then return 0; fi
    if ! kill -0 "$pid" 2>/dev/null; then break; fi
    sleep 0.25
  done
  printf 'Port-forward did not start for %s\n' "$target" >&2
  return 1
}

wait_for_http() {
  curl --noproxy '*' --silent --show-error --fail --max-time 4 --output /dev/null \
    --retry 15 --retry-delay 1 --retry-all-errors "$@"
}

expect_probe() {
  local step=$1 status=$2 body=$3 response
  shift 3
  response=$(curl --noproxy '*' --silent --show-error --max-time 4 --write-out '\n%{http_code}' "$@")
  if [[ "$response" != "$body"$'\n'"$status" ]]; then
    printf '%s expected %s %s, received\n%s\n' "$step" "$status" "$body" "$response" >&2
    return 1
  fi
  printf '%s returned %s %s\n' "$step" "$status" "$body"
}

forward_api_pod() {
  local release=$1
  kubectl wait --for=create pod -l "app.kubernetes.io/instance=$release" --timeout=60s
  api_pod=$(kubectl get pod -l "app.kubernetes.io/instance=$release" -o name)
  kubectl wait "$api_pod" --for='jsonpath={.status.phase}=Running' --timeout=120s
  start_forward "$api_pod" 8080 "$namespace" "$work_dir/$release.forward.log"
  api_url="http://$forward_address"
  wait_for_http "$api_url/healthz"
}

create_database_secret() {
  kubectl create secret generic "$1" \
    --from-literal="PENNYOS_DATABASE_URL=postgres://pennyos_runtime:pennyos_runtime_kind@postgres:5432/$2?sslmode=disable" \
    --from-literal="PENNYOS_SECRET_KEY=0303030303030303030303030303030303030303030303030303030303030303"
  kubectl create secret generic "$1-migrate" \
    --from-literal="PENNYOS_DATABASE_URL=postgres://pennyos:pennyos_kind@postgres:5432/$2?sslmode=disable"
}

run_migration() {
  local job=$1 secret=$2 condition=$3
  kubectl apply -f - <<YAML
apiVersion: batch/v1
kind: Job
metadata:
  name: $job
spec:
  backoffLimit: 0
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: $image
          imagePullPolicy: Never
          args: ["migrate", "up"]
          env:
            - name: PENNYOS_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: $secret-migrate
                  key: PENNYOS_DATABASE_URL
YAML
  if ! kubectl wait "job/$job" --for="condition=$condition" --timeout=90s; then
    kubectl logs "job/$job" || true
    return 1
  fi
}

query_postgres() {
  local database=$1
  shift
  kubectl exec postgres -- psql -XAt -v ON_ERROR_STOP=1 -U pennyos -d "$database" "$@"
}

read_fixture() {
  query_postgres pennyos \
    -c 'SELECT id, marker FROM pennyos.kind_lifecycle_fixture WHERE id = 1;' \
    -c 'SELECT version, dirty FROM public.pennyos_schema_migrations;'
}

check_fixture() {
  local step=$1 fixture
  fixture=$(read_fixture)
  printf '%s fixture row and migration ledger\n%s\n' "$step" "$fixture"
  [[ "$fixture" == "$baseline_fixture" ]]
}

cpu_request() {
  kubectl get deployment/pennyos-api -o jsonpath='{.spec.template.spec.containers[0].resources.requests.cpu}'
}

check_gateway() {
  wait_for_http -H 'Host: api.pennyos.test' "$gateway_url/readyz"
  expect_probe "$1 through Gateway" 200 OK -H 'Host: api.pennyos.test' "$gateway_url/readyz"
}

kind create cluster --name "$cluster" --kubeconfig "$KUBECONFIG" --wait 2m \
  --image kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
make docker-build IMG="$image"
kind load docker-image "$image" --name "$cluster"

kubectl create namespace "$namespace"
kubectl config set-context --current --namespace="$namespace"
kubectl run postgres --image=postgres:18.7 --port=5432 \
  --env=POSTGRES_DB=pennyos --env=POSTGRES_USER=pennyos --env=POSTGRES_PASSWORD=pennyos_kind
kubectl expose pod postgres --port=5432
create_database_secret pennyos-postgres pennyos

helm install eg oci://docker.io/envoyproxy/gateway-helm --version v1.10.0 \
  --namespace envoy-gateway-system --create-namespace
kubectl -n envoy-gateway-system rollout status deployment/envoy-gateway --timeout=180s
kubectl apply -f chart/tests/gateway.yaml
kubectl wait pod/postgres --for=condition=Ready --timeout=120s
kubectl exec postgres -- sh -ec '
  for attempt in $(seq 30); do
    pg_isready -h 127.0.0.1 -U pennyos -d pennyos && exit 0
    sleep 1
  done
  exit 1
'

query_postgres pennyos -c "CREATE ROLE pennyos_runtime LOGIN PASSWORD 'pennyos_runtime_kind';"

helm install api chart/ \
  --set "image.tag=$cluster,database.existingSecret.name=pennyos-postgres,auth.existingSecret.name=pennyos-postgres" \
  --set 'httpRoute.enabled=true,httpRoute.parentRefs[0].name=pennyos-smoke,httpRoute.parentRefs[0].sectionName=http' \
  --set 'httpRoute.hostnames[0]=api.pennyos.test'
forward_api_pod api
restart_count=$(kubectl get "$api_pod" -o jsonpath='{.status.containerStatuses[0].restartCount}')
expect_probe 'Liveness before migration' 200 OK "$api_url/healthz"
expect_probe 'Readiness before migration' 503 'NOT READY' "$api_url/readyz"

run_migration pennyos-migrate pennyos-postgres Complete
kubectl wait "$api_pod" --for=condition=Ready --timeout=90s
test "$(kubectl get "$api_pod" -o jsonpath='{.status.containerStatuses[0].restartCount}')" = "$restart_count"
expect_probe 'Readiness after migration' 200 OK "$api_url/readyz"

kubectl wait gateway/pennyos-smoke --for=condition=Programmed --timeout=120s
kubectl wait httproute/pennyos-api \
  --for='jsonpath={.status.parents[0].conditions[?(@.type=="Accepted")].status}=True' --timeout=120s
kubectl wait httproute/pennyos-api \
  --for='jsonpath={.status.parents[0].conditions[?(@.type=="ResolvedRefs")].status}=True' --timeout=120s
gateway_selector="gateway.envoyproxy.io/owning-gateway-namespace=$namespace,gateway.envoyproxy.io/owning-gateway-name=pennyos-smoke"
gateway_service=$(kubectl -n envoy-gateway-system get service -l "$gateway_selector" -o jsonpath='{.items[0].metadata.name}')
start_forward "service/$gateway_service" 80 envoy-gateway-system "$work_dir/gateway.forward.log"
gateway_url="http://$forward_address"
check_gateway 'Initial readiness'
unmatched_status=$(curl --noproxy '*' --silent --show-error --max-time 4 --output /dev/null --write-out '%{http_code}' \
  -H 'Host: other.pennyos.test' "$gateway_url/readyz")
test "$unmatched_status" = 404
printf 'Gateway returned %s for an unmatched hostname\n' "$unmatched_status"

kubectl exec -i postgres -- psql -X -v ON_ERROR_STOP=1 -U pennyos -d pennyos <<'SQL'
CREATE TABLE pennyos.kind_lifecycle_fixture (id integer PRIMARY KEY, marker text NOT NULL);
INSERT INTO pennyos.kind_lifecycle_fixture VALUES (1, 'retain-me');
SQL
baseline_fixture=$(read_fixture)
# The image embeds these zero-padded migrations. Check both the clean
# installation and the upgrade against the latest one in this checkout.
migrations=(internal/database/migrations/*.up.sql)
latest=${migrations[${#migrations[@]}-1]##*/}
expected_ledger="$((10#${latest%%_*}))|f"
[[ "$baseline_fixture" == '1|retain-me'$'\n'"$expected_ledger" ]]

# Seed the Phase 0 schema and ledger before running the approved upgrade path.
kubectl exec postgres -- createdb -U pennyos pennyos_phase0
kubectl exec -i postgres -- psql -X -v ON_ERROR_STOP=1 -U pennyos -d pennyos_phase0 <<'SQL'
CREATE SCHEMA pennyos;
CREATE TABLE public.pennyos_schema_migrations (version bigint PRIMARY KEY, dirty boolean NOT NULL);
INSERT INTO public.pennyos_schema_migrations VALUES (1, false);
CREATE TABLE pennyos.upgrade_fixture (marker text PRIMARY KEY);
INSERT INTO pennyos.upgrade_fixture VALUES ('phase-0-retained');
SQL
create_database_secret pennyos-upgrade pennyos_phase0
run_migration pennyos-migrate-upgrade pennyos-upgrade Complete
test "$(query_postgres pennyos_phase0 -c 'SELECT version, dirty FROM public.pennyos_schema_migrations;')" = "$expected_ledger"
test "$(query_postgres pennyos_phase0 -c 'SELECT marker FROM pennyos.upgrade_fixture;')" = 'phase-0-retained'
initial_cpu=$(cpu_request)
test "$initial_cpu" != 25m

helm upgrade api chart/ --reuse-values --set resources.requests.cpu=25m --wait --timeout=2m
kubectl rollout status deployment/pennyos-api --timeout=2m
test "$(cpu_request)" = 25m
check_gateway 'Readiness after upgrade'
check_fixture Upgrade

helm rollback api 1 --wait --timeout=2m
kubectl rollout status deployment/pennyos-api --timeout=2m
test "$(cpu_request)" = "$initial_cpu"
check_gateway 'Readiness after rollback'
check_fixture Rollback
helm history api

helm uninstall api --cascade foreground --wait --timeout=2m
kubectl wait --for=delete deployment/pennyos-api service/pennyos-api httproute/pennyos-api --timeout=90s
kubectl get pod/postgres service/postgres secret/pennyos-postgres -o name
check_fixture Uninstall

create_database_secret pennyos-failure pennyos_failure
helm install recovery chart/ --set "image.tag=$cluster,database.existingSecret.name=pennyos-failure,auth.existingSecret.name=pennyos-failure"
forward_api_pod recovery
expect_probe 'Liveness with unavailable database' 200 OK "$api_url/healthz"
expect_probe 'Readiness with unavailable database' 503 'NOT READY' "$api_url/readyz"

kubectl exec postgres -- createdb -U pennyos pennyos_failure
query_postgres pennyos_failure \
  -c 'CREATE TABLE public.kind_recovery_fixture (id integer PRIMARY KEY, marker text NOT NULL);' \
  -c "INSERT INTO public.kind_recovery_fixture VALUES (1, 'restore-me');"
kubectl exec postgres -- pg_dump -U pennyos --format=custom --dbname=pennyos_failure > "$work_dir/before-failure.dump"

# The initial migration creates this schema. Pre-creating it forces a real SQL failure.
query_postgres pennyos_failure -c 'CREATE SCHEMA pennyos;'
run_migration pennyos-migrate-failure pennyos-failure Failed
ledger_query='SELECT version, dirty FROM public.pennyos_schema_migrations;'
failed_ledger=$(query_postgres pennyos_failure -c "$ledger_query")
test "$failed_ledger" = '1|t'
printf 'Failed migration ledger %s\n' "$failed_ledger"
expect_probe 'Liveness after failed migration' 200 OK "$api_url/healthz"
expect_probe 'Readiness after failed migration' 503 'NOT READY' "$api_url/readyz"

kubectl exec postgres -- createdb -U pennyos pennyos_restored
kubectl exec -i postgres -- pg_restore -U pennyos --exit-on-error --dbname=pennyos_restored < "$work_dir/before-failure.dump"
create_database_secret pennyos-restored pennyos_restored
run_migration pennyos-migrate-restored pennyos-restored Complete
helm upgrade recovery chart/ --reuse-values --set database.existingSecret.name=pennyos-restored,auth.existingSecret.name=pennyos-restored --wait --timeout=2m
kubectl rollout status deployment/pennyos-recovery --timeout=2m
start_forward deployment/pennyos-recovery 8080 "$namespace" "$work_dir/restored.forward.log"
restored_url="http://$forward_address"
wait_for_http "$restored_url/readyz"
expect_probe 'Readiness after restore and migration' 200 OK "$restored_url/readyz"

fixture_query='SELECT id, marker FROM public.kind_recovery_fixture WHERE id = 1;'
restored_fixture=$(query_postgres pennyos_restored -c "$fixture_query")
test "$restored_fixture" = '1|restore-me'
test "$(query_postgres pennyos_failure -c "$fixture_query" -c "$ledger_query")" = "$restored_fixture"$'\n'"$failed_ledger"
printf 'Restore preserved fixture %s and left the failed database intact\n' "$restored_fixture"

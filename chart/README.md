# PennyOS API Helm chart

The chart runs the API behind a `ClusterIP` Service. The checkout defaults to `pennyos-api:local`, which matches `make docker-build`. Load that image into your local cluster or set `image.repository` and `image.tag` to an image your cluster can pull. Use `imagePullSecrets` for an authenticated registry.

## Build and package

```sh
make docker-build
helm package chart/
```

Set Kubernetes probe options through `livenessProbe` and `readinessProbe`. The defaults use `/healthz` for process liveness and `/readyz` for PostgreSQL and migration readiness.

## Configure PostgreSQL and install

Provision PostgreSQL outside the API release. It must be reachable from the cluster, and the migration user needs permission to create the API schema and ledger. Use a Secret in the release namespace whose key contains the PostgreSQL URL. For a local deployment, create the namespace if needed and read the URL from a protected file containing only the URL, with no trailing newline.

```sh
kubectl create namespace pennyos-review
kubectl -n pennyos-review create secret generic pennyos-postgres \
  --from-file=database-url=/path/to/protected/database-url
```

Save the Secret reference in `pennyos-values.yaml`.

```yaml
database:
  existingSecret:
    name: pennyos-postgres
    key: database-url
```

Use the same image and database Secret for the migration Job and API deployment. Update the Job image below if your chart values select a different tag or digest. For a private registry, set the Job pod's `imagePullSecrets` to the same pull Secret used by the API.

```sh
migration_job=$(kubectl -n pennyos-review create -f - -o name <<'YAML'
apiVersion: batch/v1
kind: Job
metadata:
  generateName: pennyos-migrate-
spec:
  backoffLimit: 0
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: pennyos-api:local
          imagePullPolicy: IfNotPresent
          args: ["migrate", "up"]
          env:
            - name: PENNYOS_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: pennyos-postgres
                  key: database-url
YAML
)
kubectl -n pennyos-review wait "$migration_job" --for=condition=Complete --timeout=2m
```

Install after the Job succeeds. If it fails, read its logs and follow the [migration recovery guidance](../README.md#apply-changes-and-recover).

```sh
helm install api chart/ \
  --namespace pennyos-review --values pennyos-values.yaml --wait
```

With these values, cluster workloads can check readiness at `http://pennyos-api.pennyos-review.svc:8080/readyz`.

## Upgrade, roll back, and uninstall

Verify a PostgreSQL backup before applying schema changes. Run the migration Job with the target image before upgrading. Keep schema changes compatible with the previous API image so Helm can restore that Kubernetes revision against the same database.

```sh
helm upgrade api chart/ --namespace pennyos-review --values pennyos-values.yaml --wait
helm history api --namespace pennyos-review
helm rollback api 1 --namespace pennyos-review --wait
helm uninstall api --namespace pennyos-review --wait
```

Use the known-good revision from `helm history` for rollback. Uninstall removes the API resources. PostgreSQL and its existing Secret have a separate lifecycle and retain the data and migration ledger.

## Published releases

Push to `main` or tag a commit on `main` to publish a release.

- A push to `main` publishes the tested Linux amd64 image as `ghcr.io/penny-labs/pennyos-api:latest` after API CI passes. The run must still match the tip of `main` when publication starts.
- `vX.Y.Z` runs API CI and publishes the tested Linux amd64 image to `ghcr.io/penny-labs/pennyos-api` under the version and `sha-<commit>` tags.
- `chart-vX.Y.Z` runs chart CI and publishes Helm chart version `X.Y.Z` to `oci://ghcr.io/penny-labs/charts/pennyos-api`. Set `appVersion` in `chart/Chart.yaml` to an existing API image version. The chart release pins that image by digest and can reuse it across chart versions.

Authenticate to GHCR with package read access when the packages are private, and configure a pull Secret for the cluster. Use the image digest printed in the chart release summary for the migration Job before installing the chart.

```sh
helm upgrade --install api oci://ghcr.io/penny-labs/charts/pennyos-api \
  --version 0.2.0 --namespace pennyos-review --values pennyos-values.yaml --wait
```

Retry a failed image publish job from the same workflow run while its tested image archive is available.

## Pin the image and configure Gateway API routing

Set `image.digest` to pin the registry image. When set, it takes precedence over `image.tag`.

The chart serves traffic through its internal Service by default. To expose the API through an existing Gateway, install the Gateway API CRDs and a compatible controller, then set `httpRoute.enabled: true` and configure `httpRoute.parentRefs`. Use `sectionName` to select a listener and `httpRoute.hostnames` to narrow which hostnames the route serves.

The selected listener manages TLS. If the Gateway is in another namespace, its listener must allow routes from the release namespace through `allowedRoutes`.

The [example values](examples/httproute-values.yaml) show digest pinning, pull and database Secret references, deployment and Service overrides, and attachment to an HTTPS listener. Replace the example image, digest, Secret names, Gateway reference, and hostname before installing.

```sh
helm lint chart/ --strict
helm lint chart/ --strict --values chart/examples/httproute-values.yaml
helm template api chart/
helm template api-review chart/ --namespace pennyos-review --values chart/examples/httproute-values.yaml
helm package chart/
```

## Verify on a local Kubernetes cluster

The chart CI workflow also runs a smoke test in kind. To run the same test from the repository root, use Docker, Make, Bash, curl, Helm `4.3.2`, kind `0.33.0`, and kubectl `1.36.4`.

```sh
bash chart/tests/kind-smoke.sh
```

The script builds the API image and creates a disposable cluster with a temporary kubeconfig. It checks that `/readyz` changes from `503` to `200` after migrations, routes traffic through Envoy Gateway, and verifies that a PostgreSQL fixture row survives Helm upgrade, rollback, and uninstall. It also checks liveness and readiness when a database is unavailable or a migration fails, then restores a backup into a fresh database and verifies the recovered fixture. It deletes the test cluster and its databases on exit.

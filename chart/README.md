# PennyOS API Helm chart

The chart runs the API behind a `ClusterIP` Service. The default image `pennyos-api:local` matches `make docker-build`. Load that image into your local cluster or set `image.repository` and `image.tag` to an image your cluster can pull. Use `imagePullSecrets` for an authenticated registry.

## Configure PostgreSQL

Create a Secret in the release namespace with a key containing the PostgreSQL URL. The database must be reachable from the API pods. Save the reference in a values file such as `pennyos-values.yaml`.

```yaml
database:
  existingSecret:
    name: pennyos-postgres
    key: database-url
```

Run `migrate up` from the API image with `PENNYOS_DATABASE_URL` set for that database before waiting for the rollout. `/healthz` checks that the API is running. `/readyz` requires access to PostgreSQL and a clean migration ledger.

```sh
helm upgrade --install api chart/ \
  --namespace pennyos-review --values pennyos-values.yaml --wait
```

## Pin the image and configure Gateway API routing

Set `image.digest` to pin the registry image. When set, it takes precedence over `image.tag`.

The chart serves traffic through its internal Service by default. To expose the API through an existing Gateway, install the Gateway API CRDs and a compatible controller, then set `httpRoute.enabled: true` and configure `httpRoute.parentRefs`. Use `sectionName` to select a listener and `httpRoute.hostnames` to narrow which hostnames the route serves.

The selected listener manages TLS. If the Gateway is in another namespace, its listener must allow routes from the release namespace through `allowedRoutes`.

The [example values](examples/httproute-values.yaml) show digest pinning and attachment to an HTTPS listener. Replace the example image, digest, Gateway reference, and hostname before installing.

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

The script builds the API image and creates a disposable cluster with a temporary kubeconfig. It checks that `/readyz` changes from `503` to `200` after migrations, routes traffic through Envoy Gateway, and verifies that a PostgreSQL fixture row survives Helm upgrade, rollback, and uninstall. It deletes the test cluster and its database on exit.

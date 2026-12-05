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

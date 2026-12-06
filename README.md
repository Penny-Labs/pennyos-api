# PennyOS API

## Foundation decisions

PostgreSQL stores API data and tracks embedded SQL migrations. Run migrations explicitly before serving requests that depend on the schema. The API validates startup configuration and reports migration failures without including the database URL in the diagnostic.

The current [HTTP contract](api/openapi.yaml) covers liveness and readiness. [Phase 1](https://github.com/Penny-Labs/pennyos-api/issues/3) defines identity and private-workspace isolation. Background job infrastructure can be chosen when the API has a durable workload. Personal is the default context, with independent opt-in for Household and Business.

## Run locally

Install Go 1.26.1 or newer and Make. Use `curl` for the liveness check. The first build and test run need access to download Go modules.

For the full local setup, install Docker with Compose and run `make start` from the repository root.

```sh
make start
```

This waits for PostgreSQL, applies migrations, and runs the API in the foreground. Both commands use the database published by Compose, including when you set `PENNYOS_POSTGRES_PORT` to change its host port. Verify the API is ready from a second terminal.

```sh
curl --fail --include http://127.0.0.1:8080/readyz
```

Press Ctrl+C to stop the API. Run `docker compose down` to stop PostgreSQL and preserve its data volume.

### Run the API by itself

```sh
make run
```

After `make build`, you can also start the server with `bin/pennyos-api serve`.

In a second terminal, check that the server is responding.

```sh
curl --fail --include http://127.0.0.1:8080/healthz
```

`GET /healthz` checks HTTP liveness and returns HTTP `200` with the body `OK`. The API can start with only Go and its module dependencies. It stays unready while PostgreSQL is unavailable or unconfigured.

The API reads `PENNYOS_HTTP_ADDR` from the process environment first, then from an optional `.env` in its working directory. A missing or empty setting uses `127.0.0.1:8080`.

For a persistent local override, copy `.env.example` to `.env` and edit the address. Set the variable inline to override `.env` for one run.

```sh
PENNYOS_HTTP_ADDR=127.0.0.1:8081 make run
```

```sh
curl --fail --include http://127.0.0.1:8081/healthz
```

Press Ctrl+C to stop the local server. The API process handles SIGINT and SIGTERM with a graceful shutdown.

Startup, shutdown, configuration errors, and server failures are logged as JSON to standard error.

## Local PostgreSQL and migrations

The bundled PostgreSQL 18.7 service uses disposable development credentials and publishes its port on loopback. Run `make db-start` to start PostgreSQL and print its connection URL. To run each step separately with the default port, use these commands from the repository root.

```sh
make db-start
export PENNYOS_DATABASE_URL='postgres://pennyos:pennyos_local@127.0.0.1:55432/pennyos?sslmode=disable'
make migrate-up
make run
```

To save the connection locally, uncomment the URL in your `.env`, using `.env.example` as a template. The process environment takes precedence. Set an empty value to run without a database. If you set `PENNYOS_POSTGRES_PORT` to change the Compose host port, use the same port in the URL.

Check readiness from a second terminal.

```sh
curl --include http://127.0.0.1:8080/readyz
```

Both health endpoints return `text/plain; charset=utf-8`. `/readyz` returns HTTP `200` with `OK` when PostgreSQL is reachable and the `pennyos` schema has a clean migration ledger at version 1 or later. It returns HTTP `503` with `NOT READY` while the check fails. The database check times out after two seconds.

### Apply changes and recover

Run `make migrate-up` to apply the embedded migrations. API startup opens a connection pool and checks readiness independently of migration execution. Rerunning `make migrate-up` after a successful migration is safe. The migration command records versions in `public.pennyos_schema_migrations` and exits with an error when a version is dirty.

The migration connection waits up to 10 seconds for a PostgreSQL lock and allows up to 30 seconds for each migration to execute.

For a database with data you want to keep, take and verify a backup before applying schema changes. If a migration fails, keep the original database and its ledger intact for diagnosis. Restore the last known-good backup to a separate database, verify its schema and data, and apply the corrected migration there before switching the API to that database. Changing the ledger alone cannot repair a partially applied schema.

To **delete all data** in a disposable Compose database, check the project and volume names first, then run `docker compose down --volumes`. Start the service and rerun `make migrate-up` to initialize the new volume.

## Run the container image

Build the API image and start the bundled PostgreSQL service on a dedicated Compose network.

```sh
make docker-build
docker compose -p pennyos-container up -d --wait postgres
pennyos_container_dsn='postgres://pennyos:pennyos_local@postgres:5432/pennyos?sslmode=disable'
docker run --rm --network pennyos-container_default \
  -e "PENNYOS_DATABASE_URL=$pennyos_container_dsn" pennyos-api:local migrate up
docker run --rm --network pennyos-container_default -p 127.0.0.1:8080:8080 \
  -e "PENNYOS_DATABASE_URL=$pennyos_container_dsn" pennyos-api:local serve
```

The build defaults to `pennyos-api:local`. Set `IMG` to select a different tag, for example `make docker-build IMG=pennyos-api:dev`.

The image runs as a non-root user, listens on port `8080`, and defaults to `serve`. Check `http://127.0.0.1:8080/readyz` after startup. Use `docker compose -p pennyos-container down` to stop PostgreSQL and keep its volume.

## Build and check

```sh
make check
```

`make check` runs `make build`, `make vet`, and `make test`. The build writes `bin/pennyos-api`. The unit specs run through `go test ./...`.

Run `make contract-check` to validate the [OpenAPI contract](api/openapi.yaml) and check the health probe responses against it. This check runs without PostgreSQL.

GitHub Actions runs module tidiness, lint, and tests as separate jobs on pull requests and pushes to `main`. The container image build starts after all three jobs pass and uploads `pennyos-api-image.tar` for one day. The end-to-end job loads that image and runs `make e2e-test` against fresh PostgreSQL.

Other dependent jobs can download the artifact named by `needs.build.outputs.image_artifact` and use `docker load --input pennyos-api-image.tar` to restore the tag in `needs.build.outputs.image`.

The test job checks readiness against a fresh PostgreSQL database. To reproduce that check locally, set `PENNYOS_TEST_DATABASE_URL` to a fresh, disposable PostgreSQL database and run `make integration-check`. It starts the API on `127.0.0.1:18080`, verifies that `/readyz` returns HTTP `503`, applies migrations, then checks for HTTP `200`.

Run `make help` to list the Make targets and what they do.

Run `bin/pennyos-api` to list available commands. Run `bin/pennyos-api serve --help` or `bin/pennyos-api migrate up --help` for command-specific help.

### Run the end-to-end suite locally

The suite starts the API image, verifies that `/readyz` returns HTTP `503`, runs `migrate up` from the same image, and checks for HTTP `200` on the running API. Use a fresh Compose project for each run. The final command deletes that project's disposable database volume.

```sh
make docker-build
e2e_project="pennyos-e2e-$(date +%s)-$$"
PENNYOS_POSTGRES_PORT=55433 docker compose -p "$e2e_project" up -d --wait postgres
PENNYOS_E2E_IMAGE=pennyos-api:local \
  PENNYOS_E2E_NETWORK="${e2e_project}_default" \
  PENNYOS_TEST_DATABASE_URL='postgres://pennyos:pennyos_local@postgres:5432/pennyos?sslmode=disable' \
  make e2e-test
docker compose -p "$e2e_project" down --volumes
```

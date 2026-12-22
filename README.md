# PennyOS API

PennyOS manages private workspaces, accounts, manual valuations and statement imports. The [UI](https://github.com/Penny-Labs/pennyos-app) uses this [HTTP contract](api/openapi.yaml) for sign-in, settings, activity, portfolio and net worth. Personal is available immediately. Each workspace owner can enable Household and Business separately.

## Start the whole app with Docker

For a private test, place the two checkouts side by side as `pennyos-api` and `pennyos-app`. Use Bash, OpenSSL and Docker with Compose support for `up --wait`. Run these commands from `pennyos-api`.

```sh
./scripts/local-app.sh up
./scripts/local-app.sh accounts create tester@example.test
```

Open [PennyOS](http://localhost:3000), choose **Set up account** and enter the one-time token from the second command. Choose a workspace name and password, enroll your authenticator, save the recovery codes privately and wait for the next code before signing in. Then [try the example statement](https://github.com/Penny-Labs/pennyos-app/blob/main/docs/first-workspace.md).

For a quick tour without enrollment, open [the demo](http://localhost:3000/demo). Its fictional changes disappear on reload. To exercise the database and backup paths, sign in and use **Sample records**. Choose **My records** when you are ready to enter your own data.

The `pennyos-local` Compose project builds both images from source, configures PostgreSQL, applies migrations and waits for UI-to-API readiness. Only the UI port is published, on loopback. Set `PENNYOS_APP_PORT` before starting to change the port. Keep the browser hostname `localhost`. The API-only setup below uses a separate database.

If you have Make installed, these shortcuts run the same script from the API checkout.

| Task | Make shortcut | Script |
| --- | --- | --- |
| Start or resume the full app | `make app-up` | `./scripts/local-app.sh up` |
| Check container status | `make app-status` | `./scripts/local-app.sh status` |
| Back up a running app | `make app-backup` | `./scripts/local-app.sh backup` |
| Stop the app and keep your data | `make app-down` | `./scripts/local-app.sh down` |

Before upgrading an app that holds records you want to keep, run `make app-backup` while its database is running. It writes a private PostgreSQL dump under `.pennyos-local/backups/`. Protect a separate copy of `.pennyos-local/app.env`. See [local backup and recovery](docs/deploy-and-test.md#back-up-the-local-compose-app) for a stopped app and restore checks.

`down` keeps the `pennyos-local_database` volume. Preserve its matching `.pennyos-local/app.env` file, which holds the two database passwords and encryption key. Keep this file private. Running `up` again reuses both. For a lost authenticator, see [recovery](#local-sign-in). The equivalent operator command in this stack is `./scripts/local-app.sh accounts reset tester@example.test`.

For a private Kubernetes deployment, follow the [installation, verification and recovery guide](docs/deploy-and-test.md). Use the [local finance guide](https://github.com/Penny-Labs/pennyos-app/blob/main/docs/local-finance.md) to compare workflows. Review the [phase 1–6 verification results](docs/verification.md) for schema 16 upgrade rehearsals, local tests and limitations.

## Run locally

Install Go 1.26.1 or newer and Make. Use `curl` for the liveness check. The first build and test run need access to download Go modules.

For the full local setup, install Docker with Compose and OpenSSL, then run `make start` from the repository root.

```sh
make start
```

This waits for PostgreSQL, provisions the restricted login, applies migrations with the database owner, and runs the API with the restricted login. The commands use the database published by Compose, including when you set `PENNYOS_POSTGRES_PORT` to change its host port. Verify the API is ready from a second terminal.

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

## Local sign-in

The operator creates accounts from the API host. With the default Make setup, use the restricted Compose login and the key created by `make start`.

```sh
export PENNYOS_DATABASE_URL='postgres://pennyos_runtime:pennyos_runtime_local@127.0.0.1:55432/pennyos?sslmode=disable'
export PENNYOS_SECRET_KEY="$(cat .pennyos-local/secret-key)"
go run ./cmd/api accounts create tester@example.test
```

Give the one-time setup token privately to the tester. The client sends it to `POST /v1/auth/setup/start` with kind `enroll` and the user's new password. Display the returned authenticator URI so the user can add it to their authenticator app. Submit its six-digit code and the setup token to `POST /v1/auth/setup/finish`. The response contains recovery codes. Save them somewhere private before signing in.

The password sign-in flow returns a challenge after checking the password. The MFA step checks the current authenticator code and issues an HTTP-only session cookie. A code already used for setup or sign-in is consumed for that time step. An enrolled, user-verified passkey can also sign in by itself. Use a consistent browser hostname and set `PENNYOS_AUTH_ORIGIN` to the origin where the user interacts with the API, including any nondefault port. HTTP is supported for `localhost`. Use HTTPS for other origins. The browser client can serve requests through a same-origin proxy.

If a tester still knows their password, they can exchange a saved recovery code for a reset token. If they lose all sign-in methods, verify their identity and run `go run ./cmd/api accounts reset tester@example.test`. Both paths complete setup with kind `reset`. A completed reset revokes previous sessions and passkeys and replaces the set of recovery codes. The same private workspace is available after the next sign-in.

Credential and protected connection changes require a verified passkey or password with MFA within the past five minutes. Reauthenticate through the corresponding API route when the server returns `fresh_authentication_required`. The API resolves workspace membership on each protected operation. Keep recovery codes, setup and reset tokens, and authenticator enrollment URIs private. The [OpenAPI contract](api/openapi.yaml) describes request and response fields.

## Financial records

Use the [CSV import guide](docs/imports.md) to map a bank or card export, categorize transactions and check for duplicates before applying. [Transaction rules](docs/imports.md#transaction-rules) can handle recurring descriptions. Large statements upload in parts and apply as one transaction. Try the [sample bank export](docs/examples/statement.csv) with a USD sample account.

The [financial records guide](docs/financial-records.md) explains account types, exact amounts, sources and dated statements. [Compare posted activity](docs/reports.md#compare-a-bank-or-card-statement) to a closing balance or [split a purchase](docs/reports.md#review-transactions) to see how much belongs in each budget. The [reports guide](docs/reports.md) covers cash flow, debt, portfolio, net worth and the treatment of incomplete history. The [HTTP contract](api/openapi.yaml) lists request and response fields.

## Named workspaces

Use `workspaceName` during enrollment to name the first workspace. The default is Personal. Resetting credentials preserves every workspace and the original order. `GET /v1/workspaces` returns active memberships, oldest first. Create another with `POST /v1/workspaces` and a JSON object containing `name`. Names are unique for an owner, ignoring case. Each workspace starts with Personal alone. A workspace named Business does not turn on business features.

Use the returned `workspaceId` in every workspace-specific path. Opening a workspace, reading a connection and changing a feature all recheck membership. The settings request includes the previous state so a stale tab cannot silently reverse a newer change. Disabling a feature preserves the records. Sign out on every device with `POST /v1/auth/logout-all`.

## Local PostgreSQL and migrations

The bundled PostgreSQL service uses disposable development credentials and publishes its port on loopback. `make db-start` prints the owner connection URL. The following commands run the database setup and API separately with the default port, using the key from an earlier `make start`. For a new database, run `make start` once to generate and save the key.

```sh
pennyos_migrator_url="$(make db-start)"
printf '%s\n' pennyos_runtime_local |
  PENNYOS_DATABASE_URL="$pennyos_migrator_url" go run ./cmd/api migrate provision-runtime
PENNYOS_DATABASE_URL="$pennyos_migrator_url" make migrate-up
export PENNYOS_DATABASE_URL='postgres://pennyos_runtime:pennyos_runtime_local@127.0.0.1:55432/pennyos?sslmode=disable'
# Supply the saved key for this database. Generate a key only on first use.
export PENNYOS_SECRET_KEY="$(cat .pennyos-local/secret-key)"
make run
```

For a retained database, reuse its saved encryption key. `make start` stores its generated key in `.pennyos-local/secret-key`. Preserve the key with the database backup so existing authenticator secrets and fixture credentials can be read after restore. Set the database URLs and key through the process environment or a protected `.env` file. A migration or role setup command needs its own owner URL. The API process uses only the restricted URL. PostgreSQL roles are shared by databases on the same cluster. Use the existing role password when provisioning another database on that cluster.

Both health endpoints return `text/plain; charset=utf-8`. `/readyz` returns HTTP `200` when the key is configured, the restricted login can connect, and the schema has a clean migration ledger at version 16 or later. It returns `503` otherwise. The database check times out after two seconds.

### Apply changes and recover

Run `make migrate-up` to apply the embedded migrations. API startup opens a connection pool and checks readiness independently of migration execution. Rerunning `make migrate-up` after a successful migration is safe. The migration command records versions in `public.pennyos_schema_migrations` and exits with an error when a version is dirty.

The migration connection waits up to 10 seconds for a PostgreSQL lock and allows up to 30 seconds for each migration to execute.

For a database with data you want to keep, take and verify a backup before applying schema changes. If a migration fails, keep the original database and its ledger intact for diagnosis. Restore the last known-good backup to a separate database, verify its schema and data, and apply the corrected migration there before switching the API to that database. Changing the ledger alone cannot repair a partially applied schema.

To **delete all data** in a disposable Compose database, check the project and volume names first, then run `docker compose down --volumes`. Run `make start` to initialize the new volume and set up the runtime login.

## Run the container image

Build the API image and start the bundled PostgreSQL service on a dedicated Compose network. This example uses disposable database credentials. Save and reuse the key if you keep this database.

```sh
make docker-build
docker compose -p pennyos-container up -d --wait postgres
pennyos_migrator_url='postgres://pennyos:pennyos_local@postgres:5432/pennyos?sslmode=disable'
pennyos_runtime_url='postgres://pennyos_runtime:pennyos_runtime_local@postgres:5432/pennyos?sslmode=disable'
printf '%s\n' pennyos_runtime_local |
  docker run --rm -i --network pennyos-container_default \
    -e "PENNYOS_DATABASE_URL=$pennyos_migrator_url" pennyos-api:local migrate provision-runtime
docker run --rm --network pennyos-container_default \
  -e "PENNYOS_DATABASE_URL=$pennyos_migrator_url" pennyos-api:local migrate up
# Keep this project’s key with its own database backups.
mkdir -p .pennyos-local
if [ ! -e .pennyos-local/container-key ]; then
  (umask 077 && openssl rand -hex 32 > .pennyos-local/container-key)
fi
export PENNYOS_SECRET_KEY="$(cat .pennyos-local/container-key)"
docker run --rm --network pennyos-container_default -p 127.0.0.1:8080:8080 \
  -e "PENNYOS_DATABASE_URL=$pennyos_runtime_url" -e PENNYOS_SECRET_KEY pennyos-api:local serve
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

The test job checks readiness and two-user workspace isolation in PostgreSQL. Set `PENNYOS_TEST_DATABASE_URL` to the owner login for a fresh disposable database. Set `PENNYOS_TEST_RUNTIME_DATABASE_URL` to that database's `pennyos_runtime` URL and `PENNYOS_TEST_RUNTIME_PASSWORD` to the password in the runtime URL. Run `make integration-check` to check readiness before and after migration and exercise the authorization, account, import, activity and valuation suites against PostgreSQL.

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

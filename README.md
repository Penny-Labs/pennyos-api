# PennyOS API

## Run locally

Install Go 1.26.1 or newer and Make. Use `curl` for the liveness check. The first build and test run need access to download Go modules.

```sh
make run
```

In a second terminal, check that the server is responding.

```sh
curl --fail --include http://127.0.0.1:8080/healthz
```

`GET /healthz` returns HTTP `200` with `Content-Type: text/plain; charset=utf-8` and the body `OK`. It checks HTTP liveness. This starter requires no database, provider credentials, or local dependencies beyond Go.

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

## Build and check

```sh
make check
```

`make check` runs `make build`, `make vet`, and `make test`. The build writes `bin/pennyos-api`. The Ginkgo and Gomega specs run through `go test ./...`.

See the [repository inventory](docs/pennyos/REPOSITORY_INVENTORY.md) for the Phase 0 baseline and archive review.

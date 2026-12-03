# API Phase 0 repository inventory

## Starting revision

On November 30, 2026, the API checkout was clean on `main` at `1578025f8b528631307f33c2e5b36f71e35bb3a7`. The only tracked files were `README.md` and `go.mod`. The module was `github.com/penny-labs/pennyos-api` with a Go 1.26.1 directive and no dependencies. No repository or ancestor `AGENTS.md` or `AGENTS.override.md` applied.

The repository had no executable package, API routes, persistence or migrations, identity or tenant controls, jobs, provider adapters, fixtures, tests, CI, container build, or Helm chart.

## Observed baseline checks

The checks used Go 1.26.1 on `darwin/arm64` and a writable temporary `GOCACHE`.

| Command | Exit | Observed result |
| --- | ---: | --- |
| `go list ./...` | 0 | `./...` matched no packages. |
| `go build ./...` | 0 | `./...` matched no packages. No application was built. |
| `go vet ./...` | 1 | `./...` matched no packages. `no packages to vet`. |
| `go test ./...` | 1 | `./...` matched no packages. `no packages to test`. |

## Archive review and reuse

The sibling archive `archive/penny` contains a Chi router with `/healthz` independent of persistence and a separate `/readyz` check (`internal/api/router.go` and `internal/api/router_health_test.go`). Chunk 1 carries forward that liveness contract with a standalone handler. The archived router also wires authentication and finance services, and its initial migration (`hack/migrations/000001_init.up.sql`) creates legacy users and bank-account tables. Evaluate persistence and authentication separately against the current workspace model. The sibling `archive/penny_os` is a Nuxt client.

## HTTP starter verification

- `go build ./...`, `go vet ./...`, and `go test ./...` passed with Go 1.26.1 on `darwin/arm64`. The route tests cover the liveness response, an unsupported method, and an unknown route.
- The compiled API returned HTTP `200` with the plain-text body `OK` on both the default `127.0.0.1:8080` and the override `PENNYOS_HTTP_ADDR=127.0.0.1:8081`. The default run exited with code `0` after SIGINT, and the override run exited with code `0` after SIGTERM.

The next API review checkpoint is local PostgreSQL, migration recovery, and database-backed readiness.

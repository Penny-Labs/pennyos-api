API_COMMAND := go run ./cmd/api
DB_START_COMMAND := ./scripts/start-postgres.sh
IMG ?= pennyos-api:local

.PHONY: build docker-build run start db-start vet test contract-check integration-check e2e-test check migrate-up help

build: ## Build the API binary
	go build -o bin/pennyos-api ./cmd/api

docker-build: ## Build the API container image
	DOCKER_BUILDKIT=1 docker build -t "$(IMG)" .

run: ## Run the API with the current configuration
	$(API_COMMAND) serve

start: ## Start local PostgreSQL, apply migrations, and run the API
	@set -e; \
	PENNYOS_DATABASE_URL=$$($(DB_START_COMMAND)); \
	export PENNYOS_DATABASE_URL; \
	$(API_COMMAND) migrate up; \
	exec $(API_COMMAND) serve

db-start: ## Start local PostgreSQL and print its connection URL
	@$(DB_START_COMMAND)

vet: ## Run Go vet
	go vet ./...

test: ## Run the Go test suites
	go test ./...

contract-check: ## Validate OpenAPI against the HTTP router
	go test -count=1 -v ./internal/server -ginkgo.label-filter=contract -ginkgo.fail-on-empty

integration-check: build ## Verify readiness before and after PostgreSQL migrations
	./scripts/check-postgres-readiness.sh

e2e-test: ## Run the end-to-end tests against a loaded API image
	go test -count=1 -v -tags=e2e ./test/e2e

check: build vet test ## Build, vet, and test the API

migrate-up: ## Apply migrations to the configured database
	$(API_COMMAND) migrate up

help: ## List available Make targets
	@awk 'BEGIN { FS = ":.*## "; print "Available targets" } /^[a-z][a-z0-9-]*:.*## / { printf "  %-18s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

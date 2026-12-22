API_COMMAND := go run ./cmd/api
DB_START_COMMAND := ./scripts/start-postgres.sh
IMG ?= pennyos-api:local

.PHONY: build docker-build run start app-up app-status app-backup app-down db-start vet test contract-check integration-check e2e-test check migrate-up help

build: ## Build the API binary
	go build -o bin/pennyos-api ./cmd/api

docker-build: ## Build the API container image
	DOCKER_BUILDKIT=1 docker build -t "$(IMG)" .

run: ## Run the API with the current configuration
	$(API_COMMAND) serve

start: ## Start local PostgreSQL, apply migrations, and run the API
	./scripts/start-api.sh

app-up: ## Build and start the local UI, API, and PostgreSQL
	./scripts/local-app.sh up

app-status: ## Show the local app containers and their status
	./scripts/local-app.sh status

app-backup: ## Save a private database dump from the running local app
	./scripts/local-app.sh backup

app-down: ## Stop and remove the local app containers, keeping data and credentials
	./scripts/local-app.sh down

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

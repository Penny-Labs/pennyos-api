API_COMMAND := go run ./cmd/api
DB_START_COMMAND := ./scripts/start-postgres.sh

.PHONY: build run start db-start vet test check migrate-up help

build: ## Build the API binary
	go build -o bin/pennyos-api ./cmd/api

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

check: build vet test ## Build, vet, and test the API

migrate-up: ## Apply migrations to the configured database
	$(API_COMMAND) migrate up

help: ## List available Make targets
	@awk 'BEGIN { FS = ":.*## "; print "Available targets" } /^[a-z][a-z-]*:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

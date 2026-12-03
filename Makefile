.PHONY: build run vet test check

build:
	go build -o bin/pennyos-api ./cmd/api

run:
	go run ./cmd/api

vet:
	go vet ./...

test:
	go test ./...

check: build vet test

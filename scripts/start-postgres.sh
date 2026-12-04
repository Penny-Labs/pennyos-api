#!/bin/sh
set -eu

docker compose up -d --wait postgres >&2
database_addr=$(docker compose port postgres 5432)

case "$database_addr" in
    127.0.0.1:[0-9]*) ;;
    *)
        printf '%s\n' 'Expected a loopback port for the Compose postgres service.' >&2
        exit 1
        ;;
esac

printf 'postgres://pennyos:pennyos_local@%s/pennyos?sslmode=disable\n' "$database_addr"

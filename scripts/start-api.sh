#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
admin_url=$(./scripts/start-postgres.sh)
runtime_url=$(printf '%s' "$admin_url" | sed 's#//pennyos:pennyos_local@#//pennyos_runtime:pennyos_runtime_local@#')

printf '%s\n' pennyos_runtime_local |
    PENNYOS_DATABASE_URL="$admin_url" go run ./cmd/api migrate provision-runtime
PENNYOS_DATABASE_URL="$admin_url" go run ./cmd/api migrate up

if [ -z "${PENNYOS_SECRET_KEY:-}" ]; then
    umask 077
    mkdir -p .pennyos-local
    if [ ! -s .pennyos-local/secret-key ]; then
        key_file=$(mktemp .pennyos-local/key.XXXXXXXX)
        trap 'rm -f "$key_file"' EXIT
        openssl rand -hex 32 > "$key_file"
        ln "$key_file" .pennyos-local/secret-key 2>/dev/null || test -s .pennyos-local/secret-key
        rm -f "$key_file"
        trap - EXIT
    fi
    PENNYOS_SECRET_KEY=$(cat .pennyos-local/secret-key)
fi
export PENNYOS_SECRET_KEY
export PENNYOS_DATABASE_URL="$runtime_url"
exec go run ./cmd/api serve

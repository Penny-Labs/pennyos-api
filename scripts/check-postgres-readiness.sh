#!/bin/sh
set -eu

: "${PENNYOS_TEST_DATABASE_URL:?Set PENNYOS_TEST_DATABASE_URL to a fresh disposable PostgreSQL database}"
export PENNYOS_DATABASE_URL="$PENNYOS_TEST_DATABASE_URL"
export PENNYOS_HTTP_ADDR=127.0.0.1:18080
base_url="http://$PENNYOS_HTTP_ADDR"

bin/pennyos-api serve &
api_pid=$!

cleanup() {
    kill "$api_pid" 2>/dev/null || :
    wait "$api_pid" || :
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

expect_readiness() {
    status=$1
    body=$2
    kill -0 "$api_pid"
    response=$(curl --noproxy '*' --silent --show-error --max-time 4 \
        --write-out '\n%{http_code}' "$base_url/readyz")
    if [ "$response" != "$(printf '%s\n%s' "$body" "$status")" ]; then
        printf 'Expected /readyz to return HTTP %s with body %s\nReceived response and status\n%s\n' \
            "$status" "$body" "$response" >&2
        return 1
    fi
    printf '/readyz returned HTTP %s\n' "$status"
}

if ! curl --noproxy '*' --silent --fail --max-time 2 \
    --retry 15 --retry-delay 1 --retry-connrefused "$base_url/healthz" >/dev/null; then
    printf 'The API did not become live at %s/healthz\n' "$base_url" >&2
    exit 1
fi
expect_readiness 503 'NOT READY'
bin/pennyos-api migrate up
expect_readiness 200 OK

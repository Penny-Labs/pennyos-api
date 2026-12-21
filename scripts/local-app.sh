#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Keep this stack separate from the API-only development database.
project=pennyos-local
config=.pennyos-local/app.env
unset LOCAL_APP_OWNER LOCAL_APP_RUNTIME LOCAL_APP_KEY

compose() {
  docker compose --project-name "$project" --env-file "$config" -f compose.app.yaml "$@"
}

initialize_config() {
  if [[ -f "$config" ]]; then return; fi
  if docker volume inspect "${project}_database" >/dev/null 2>&1; then
    echo "The database already exists. Restore its matching $config before starting." >&2
    exit 1
  fi
  umask 077
  mkdir -p .pennyos-local
  temporary=$(mktemp .pennyos-local/app.XXXXXXXX)
  trap 'rm -f "$temporary"' EXIT
  {
    printf 'LOCAL_APP_OWNER='
    openssl rand -hex 24
    printf 'LOCAL_APP_RUNTIME='
    openssl rand -hex 24
    printf 'LOCAL_APP_KEY='
    openssl rand -hex 32
  } > "$temporary"
  ln "$temporary" "$config"
}

case "${1:-}" in
  up)
    initialize_config
    compose build api ui
    compose up --detach --wait postgres
    sed -n 's/^LOCAL_APP_RUNTIME=//p' "$config" |
      compose run --rm -T migrate migrate provision-runtime
    compose run --rm -T migrate
    compose up --detach --wait api ui
    printf 'Open http://localhost:%s\n' "${PENNYOS_APP_PORT:-3000}"
    ;;
  accounts)
    compose exec -T api /pennyos-api "$@"
    ;;
  down)
    compose down
    ;;
  status)
    compose ps
    ;;
  *)
    echo "Usage: $0 up | accounts create EMAIL | accounts reset EMAIL | status | down" >&2
    exit 2
    ;;
esac

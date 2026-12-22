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

backup_database() {
  if [[ ! -f "$config" || -z "$(compose ps --status running -q postgres)" ]]; then
    echo "The local app database must be running. See docs/deploy-and-test.md for a stopped stack." >&2
    exit 1
  fi
  umask 077
  mkdir -p .pennyos-local/backups
  destination=$(mktemp -d ".pennyos-local/backups/$(date -u +%Y%m%dT%H%M%SZ)-XXXXXXXX")
  temporary="$destination/pennyos.partial"
  trap 'rm -f "$temporary"' EXIT
  # Keep unfinished source files and live sign-in state out of the archive.
  compose exec -T postgres pg_dump -U pennyos -Fc \
    --exclude-table-data=pennyos.import_uploads --exclude-table-data=pennyos.import_parts \
    --exclude-table-data=pennyos.sessions --exclude-table-data=pennyos.auth_flows \
    pennyos > "$temporary"
  # Read through the entire archive before publishing its final name.
  compose exec -T postgres pg_restore --exit-on-error --file=/dev/null < "$temporary"
  mv "$temporary" "$destination/pennyos.dump"
  printf 'Database backup saved to %s/pennyos.dump\n' "$destination"
  printf 'Keep this dump private. Save a separate protected copy of %s for recovery.\n' "$config"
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
  backup)
    backup_database
    ;;
  down)
    compose down
    ;;
  status)
    compose ps
    ;;
  *)
    echo "Usage: $0 up | accounts create EMAIL | accounts reset EMAIL | backup | status | down" >&2
    exit 2
    ;;
esac

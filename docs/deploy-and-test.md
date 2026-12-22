# Deploy and test PennyOS privately

Use [the Docker quick start](../README.md#start-the-whole-app-with-docker) for a single-machine trial. This guide covers the two Helm releases, a separate PostgreSQL database and a recovery rehearsal. Start with fictional data. The supported inputs are manual entries and the [documented CSV](imports.md). Each workspace has one manager. No institution, trading or external identity credentials are needed.

## Back up the local Compose app

For the full stack started by `make app-up`, run `make app-backup` from the API checkout before upgrading. This reads the running `pennyos-local` database without stopping the app. Each run creates a new private directory under `.pennyos-local/backups/`. The command checks that PostgreSQL can read the archive before printing the path to `pennyos.dump`. A successful read is only the first check. Rehearse a restore before relying on the backup.

If you already ran `make app-down`, start only the existing database. The following commands check for the stored configuration and volume before starting PostgreSQL. They leave the application and migrations stopped.

```sh
test -f .pennyos-local/app.env &&
  docker volume inspect pennyos-local_database >/dev/null &&
  docker compose --project-name pennyos-local --env-file .pennyos-local/app.env \
    -f compose.app.yaml up --detach --wait --no-recreate postgres &&
  make app-backup
```

Run `make app-down` again to leave the stack stopped. If either check fails, locate the matching key file and volume before proceeding.

The archive contains private financial and account data. PostgreSQL compresses the data and leaves the archive **unencrypted**. Keep it in protected storage away from the test host. Store a separate protected copy of `.pennyos-local/app.env` with the matching encryption key and database passwords. The backup excludes current sessions, pending sign-in and setup challenges, and unfinished CSV uploads. It preserves saved previews, applied imports, edits, rules and plans.

To verify a trusted dump, use the [recovery steps](#back-up-and-rehearse-recovery) below with a separate empty database, the original owner `pennyos`, and the restricted `pennyos_runtime` role. Start at `pg_restore` with `BACKUP_DIR` set to the directory containing the dump. A restored app needs a new sign-in with the original authenticator or another configured method. Check a known balance and a previously edited transaction before considering a cutover. Keep the source volume and its configuration intact.

## Choose the builds and browser address

Keep the [matching API and UI checkouts](verification.md#current-builds-for-local-testing) in sibling directories. Run the examples from `pennyos-api`. Both charts accept an image digest. Use the chart directories in the checkouts for this checkpoint. A push to `main` publishes images only. The historical chart versions in the registry refer to earlier software.

| Setting | API | UI |
| --- | --- | --- |
| Image | `ghcr.io/penny-labs/pennyos-api` | `ghcr.io/penny-labs/pennyos-app` |
| Main build | `latest` for Linux amd64 | `sha-<full UI commit>` for Linux amd64 and arm64 |
| Release and internal Service | `api` creates `pennyos-api:8080` | `ui` creates `ui-pennyos-ui:3000` |
| Browser address | `auth.origin` must match the UI origin exactly | Use one stable hostname for sign-in and passkeys |

Save both Git revisions, both registry digests, Helm values and the matching database backup reference. Copy the `sha256:…` values from the successful image workflow summaries into `API_DIGEST` and `UI_DIGEST` in your shell. Pin the tested digests even if a newer build becomes available. Use an amd64 node for the published API image. On an arm64-only test cluster build the API for the target architecture and use a registry you control.

Use a private cluster and trusted internal network. The example uses `http://localhost:3000` through a port-forward. For a [UI Gateway](https://github.com/Penny-Labs/pennyos-app/blob/main/chart/README.md#route-through-a-gateway), terminate TLS there, set `auth.origin` to the exact HTTPS address including any nonstandard port and omit paths or trailing slashes. Keep the API HTTPRoute disabled. Route the browser to the UI, including `/api/*`. The UI proxies sign-in, sessions and financial requests. Keep request bodies, cookies, setup tokens, query strings and database URLs out of access logs.

Only the API needs optional outbound access for [bank icons](financial-records.md#bank-icons). With DNS and HTTPS access it can request a public icon directly from a recognized institution. If you keep the API isolated, the UI shows initials and the local finance tools still work. Leave caching disabled for these authenticated responses.

## Prepare PostgreSQL and secrets

Use a dedicated PostgreSQL database. The local checks used PostgreSQL 18.7. Prepare these protected files outside both checkouts. The example uses `$PRIVATE_DIR` for their directory. Store single values with no trailing newline.

| File | Contents |
| --- | --- |
| `migration-url` | PostgreSQL connection URL for the schema and ledger owner |
| `runtime-url` | URL for the same database with the restricted `pennyos_runtime` login |
| `runtime-password` | The raw password for that login, before URL encoding |
| `auth-key` | One saved 32-byte encryption key as 64 hex characters |

Use verified TLS for remote database connections. For a new installation generate the key once, for example with `openssl rand -hex 32` in a protected environment. Keep a separately protected recovery copy. An existing database must retain its matching key. A valid new key can pass readiness while making stored authenticator and fixture secrets unreadable.

Provision the login once per PostgreSQL **cluster**. Use a bootstrap connection with role creation rights and network access to the database. If the migration owner lacks those rights, use a separate bootstrap URL for this step. The command checks the password of an existing role and leaves it unchanged. The server rejects privileged runtime logins and owners of the PennyOS schema or tables.

```sh
: "${PRIVATE_DIR:?Set the directory containing protected files}"
make build
PENNYOS_DATABASE_URL="$(cat "$PRIVATE_DIR/migration-url")" \
  bin/pennyos-api migrate provision-runtime < "$PRIVATE_DIR/runtime-password"
```

On a first install, create the namespace and two Secrets. For upgrades use the existing namespace and verified Secrets. Configure registry pull credentials for private packages on both releases and the migration Job as needed.

```sh
kubectl create namespace pennyos-review
kubectl -n pennyos-review create secret generic pennyos-runtime \
  --from-file=database-url="$PRIVATE_DIR/runtime-url" \
  --from-file=auth-key="$PRIVATE_DIR/auth-key"
kubectl -n pennyos-review create secret generic pennyos-migrator \
  --from-file=database-url="$PRIVATE_DIR/migration-url"
```

## Migrate, install and verify

Before upgrading a database you plan to keep, take a backup and rehearse the restore below. Stop writes during an incompatible change. Run the [migration Job](../chart/README.md#configure-postgresql-and-install) with its image set to `ghcr.io/penny-labs/pennyos-api@` followed by the chosen API digest. Wait for completion. The Job gets the owner URL. The running API only needs the restricted URL and the key. The migration ledger in `public.pennyos_schema_migrations` should show version 17 and `dirty = false` for this checkpoint.

Schema 17 adds an optional institution name to each account. Existing accounts start with that field empty. Upgrade the database and API before the UI so users can save a bank when adding or editing an account. Older clients can still edit other account details without clearing the bank.

Schema 15 stores splits on the original transaction. Schema 16 keeps removed manual entries available for restoration. Roll out the matching API first, then the UI. An older API could include removed purchases or ignored amounts in reports. Before rolling back, restore a compatible backup or keep all writes and reads stopped until the matching API is available.

Schema 14 keeps the sign-in cookie choice when a user verifies their identity again or changes their password or authenticator. Existing sessions retain their previous expiration. Update the API before the UI so both password and passkey sign-ins accept this option. The server still enforces a 12-hour session lifetime.

Schema 13 adds reversible account archiving. Archived accounts keep their source history, statements, rules and transactions. Earlier binaries would count archived balances as active again. Upgrade the API before using the new account controls.

Schema 12 records the last edit time of new and updated rules. Complete the API rollout before enabling grouped rules in the UI. Earlier binaries cannot interpret those conditions and may match more entries than intended. Keep the newer API when rolling back only the UI.

Schema 11 adds `pennyos.workspace_plans`. Include this table in every backup. It holds budgets, categories, tags, schedules, goals, alert preferences, credit history and saved column mappings. Each section belongs to a workspace, data mode and selection of views. Credit history and alert preferences also belong to the signed-in user.

Schema 10 adds personal edits to transactions. Existing rows start with empty details. Upgrade the API before the UI. If reverting to an older API, its reports omit these edits and may count pending or ignored entries.

Schema 9 lets the runtime login decline an unconfirmed source match within a workspace. A row-level policy protects verified sources. The migration leaves existing records intact. Upgrade the API before the UI so that source review, paged history and concurrent correction checks are available. If you need to roll back, switch the UI back first.

Schema 8 keeps earlier inline and paged previews. It adds preview edits, deletion of unapplied imports and account-specific transaction rules. Complete the API rollout before upgrading the UI and resuming imports. Older API binaries ignore rule results and cannot safely apply edited previews. Include the new table and columns in backups. After accepting edits, use a compatible API for rollback or restore a matching backup.

The restricted database role needs `TEMPORARY` on the PennyOS database to track repeated transaction IDs during a large upload. This privilege does not grant schema creation rights. Allow space for temporary upload data, database work files and durable transaction history. Each upload request stays within the regular 2 MiB JSON envelope. Size any gateway response timeout for the largest import or history review you expect to apply in one transaction.

```sh
: "${API_DIGEST:?Supply the verified API digest}"
: "${UI_DIGEST:?Supply the verified UI index digest}"

helm upgrade --install api chart/ -n pennyos-review --wait \
  --set-string image.repository=ghcr.io/penny-labs/pennyos-api \
  --set-string "image.digest=$API_DIGEST" \
  --set-string database.existingSecret.name=pennyos-runtime \
  --set-string database.existingSecret.key=database-url \
  --set-string auth.existingSecret.name=pennyos-runtime \
  --set-string auth.existingSecret.key=auth-key \
  --set-string auth.origin=http://localhost:3000

helm upgrade --install ui ../pennyos-app/chart/ -n pennyos-review --wait \
  --set-string image.repository=ghcr.io/penny-labs/pennyos-app \
  --set-string "image.digest=$UI_DIGEST" \
  --set-string 'env[0].name=NUXT_API_BASE_URL' \
  --set-string 'env[0].value=http://pennyos-api.pennyos-review.svc:8080'

kubectl -n pennyos-review port-forward service/ui-pennyos-ui 3000:3000
```

Keep the port-forward running. In a second terminal check readiness and obtain an enrollment token for your tester. Use a private terminal because the second command prints the one-time token.

```sh
curl --fail http://localhost:3000/api/status
kubectl -n pennyos-review exec deployment/pennyos-api -- /pennyos-api accounts create tester@example.test
```

Expect `{"status":"ready"}`. The UI's `/healthz` checks its own process only. Open [PennyOS](http://localhost:3000), choose **Set up account**, and follow the [first workspace walkthrough](https://github.com/Penny-Labs/pennyos-app/blob/main/docs/first-workspace.md). Leave `NUXT_PUBLIC_FIXTURES_ENABLED` off. **Sample records** uses the real API and an isolated data mode.

Before letting others test, confirm that a second workspace opens empty, a second user cannot open the first user's saved link, and signing out in one tab removes the private view in another. Verify that Household and Business start disabled. Save recovery codes privately and test reauthentication. Use the same hostname for passkeys on subsequent visits.

## Back up and rehearse recovery

Back up the database, including the ledger and all schemas, plus a separately secured copy of the matching key. Exclude the contents of `import_uploads` and `import_parts` from logical dumps. These unlogged tables temporarily hold original statement fragments, which may include unmapped fields or other accounts. The API rejects drafts after an hour of inactivity and checks for expired drafts every five minutes. A failover can discard unfinished uploads. Saved imports and their row decisions belong in the backup. Retain the original owner role name, the runtime role configuration and the browser origin. Test each backup on an isolated database before relying on it.

The examples assume PostgreSQL service profiles with protected credentials. Configure `pennyos_source` for the source database and `pennyos_restore` for a **different, empty** database. Verify the host, database name and owner on each. Create the original owner and restricted role first if restoring onto another cluster. Use compatible PostgreSQL client tools and a new private backup directory.

```sh
umask 077
: "${BACKUP_DIR:?Supply a new private backup directory}"
PGSERVICE=pennyos_source pg_dump -Fc --exclude-table-data=pennyos.import_uploads \
  --exclude-table-data=pennyos.import_parts --file="$BACKUP_DIR/pennyos.dump"
pg_restore --exit-on-error --dbname='service=pennyos_restore' "$BACKUP_DIR/pennyos.dump"
psql 'service=pennyos_restore' -X -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
DELETE FROM pennyos.sessions;
DELETE FROM pennyos.auth_flows;
COMMIT;
SELECT version, dirty FROM public.pennyos_schema_migrations;
SQL
```

Clear restored sessions and pending challenges, including outstanding setup tokens, **only in the isolated restored database**. Compare revocations and password, passkey, authenticator or recovery-code changes since the backup. Revoke or reset affected access before opening the restored system. A backup may predate a credential change or the deletion of a fixture secret.

Point a separate API at the copy with its restricted login and original key. Apply any required migrations there. Verify readiness, a new MFA login, workspace access and a known balance and transaction. Check that another user is denied. The UI's `yarn test:paired` rehearses these steps on disposable databases and also decrypts, reads and revokes a fixture connection.

## Recover a failed upgrade

1. Stop writes and record the failed revision, migration version, dirty flag and sanitized Job diagnostics. Preserve the failed database for investigation. Never clear a dirty flag to force readiness.
2. If the schema is compatible, use `helm history` and roll back the affected release to its verified prior revision. Retest the pair. Helm rollback changes Kubernetes resources only.
3. For incompatible or partial migrations, restore the last known-good backup to a new database. Reconcile later writes before cutover. Test the old pair on the restored schema or apply and verify the corrected migration on the copy.
4. Update both database references for the recovered database, keep its matching encryption key, restart the affected workloads and repeat the access checks. Keep the original database isolated until the recovery is accepted.

## Rotate credentials and retire test data

- Coordinate runtime password changes across every database using the cluster-wide login. Update the role through a protected administrator session, replace the runtime URL Secret, restart API pods and verify fresh connections. Update migration credentials separately.
- Recover a lost authenticator with the password and a saved recovery code, or verify the user's identity before issuing an operator reset. Completing reset invalidates prior sessions and passkeys. See [local sign-in](../README.md#local-sign-in).
- This checkpoint has no online encryption-key rotation. Preserve the original key for every retained backup. A key change requires a verified re-encryption migration or a fresh test installation. Replacing the key alone can lose access to existing encrypted records.
- Revoking a fixture connection removes its encrypted credential and blocks future reads. Revocation metadata remains. Disabling a financial view hides its records and preserves them for reactivation. Account edits, imports, rejected previews and revisions can persist in the database and backups.
- The operator decides how long to keep a private trial. There is no per-user erasure workflow or automatic purge of financial history. Use an isolated database for the trial. At retirement stop access, confirm the exact database or volume and dispose of it, retained copies and associated secrets according to the chosen retention period. Uninstalling Helm releases or stopping Compose leaves persistent data intact.

Review [what was tested](verification.md) before expanding the audience or using sensitive data.

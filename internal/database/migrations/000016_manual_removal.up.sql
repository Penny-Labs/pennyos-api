BEGIN;

-- Retain the source identity, revisions and user edits for restoration.
ALTER TABLE pennyos.activity ADD COLUMN removed_at timestamptz;
GRANT UPDATE (removed_at) ON pennyos.activity TO pennyos_runtime;
CREATE INDEX removed_activity ON pennyos.activity (workspace_id, account_id)
    WHERE removed_at IS NOT NULL;

COMMIT;

BEGIN;

ALTER TABLE pennyos.accounts ADD COLUMN archived_at timestamptz;
GRANT UPDATE (archived_at) ON pennyos.accounts TO pennyos_runtime;

COMMIT;

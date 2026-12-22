BEGIN;

-- Historical edits were not timestamped. Leave the last change unknown
-- for older versions rather than attributing them to the migration.
ALTER TABLE pennyos.transaction_rules ADD COLUMN updated_at timestamptz;
UPDATE pennyos.transaction_rules SET updated_at=created_at WHERE version=1;
ALTER TABLE pennyos.transaction_rules ALTER COLUMN updated_at SET DEFAULT clock_timestamp();
GRANT UPDATE (updated_at) ON pennyos.transaction_rules TO pennyos_runtime;

COMMIT;

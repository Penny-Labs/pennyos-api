BEGIN;

-- Keep personal allocations off the immutable source revisions.
ALTER TABLE pennyos.activity ADD COLUMN split_plan jsonb;
GRANT UPDATE (split_plan) ON pennyos.activity TO pennyos_runtime;

COMMIT;

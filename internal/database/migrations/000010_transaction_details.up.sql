BEGIN;

-- User edits belong to the stable transaction, never the statement revision.
ALTER TABLE pennyos.activity
    ADD COLUMN details jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN detail_version integer NOT NULL DEFAULT 0;
GRANT UPDATE (details, detail_version) ON pennyos.activity TO pennyos_runtime;

COMMIT;

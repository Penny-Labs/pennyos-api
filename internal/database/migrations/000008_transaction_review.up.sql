BEGIN;

-- A draft owns its decisions. Applied imports are permanent evidence for
-- revisions, including successful replays which wrote no new revisions.
ALTER TABLE pennyos.imports ADD COLUMN review_version integer NOT NULL DEFAULT 0;
ALTER TABLE pennyos.import_rows
    DROP CONSTRAINT import_rows_workspace_id_import_id_fkey,
    ADD FOREIGN KEY (workspace_id,import_id) REFERENCES pennyos.imports(workspace_id,id) ON DELETE CASCADE;
CREATE POLICY discard_unapplied ON pennyos.imports AS RESTRICTIVE FOR DELETE
    USING (status <> 'applied');
CREATE POLICY edit_preview ON pennyos.import_rows AS RESTRICTIVE FOR UPDATE
    USING (EXISTS (SELECT FROM pennyos.imports i
        WHERE i.workspace_id=import_rows.workspace_id AND i.id=import_rows.import_id AND i.status='preview'));
GRANT DELETE, UPDATE (review_version) ON pennyos.imports TO pennyos_runtime;
GRANT UPDATE (decision) ON pennyos.import_rows TO pennyos_runtime;

-- Rules belong to one account, which fixes the workspace and data mode.
-- Capture the outcome separately from both the source and manual edits.
CREATE TABLE pennyos.transaction_rules (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    version integer NOT NULL DEFAULT 1,
    definition jsonb NOT NULL,
    PRIMARY KEY (workspace_id,id),
    FOREIGN KEY (workspace_id,account_id) REFERENCES pennyos.accounts(workspace_id,id)
);
CREATE INDEX rules_by_account ON pennyos.transaction_rules(workspace_id,account_id);
ALTER TABLE pennyos.transaction_rules ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_rules ON pennyos.transaction_rules USING (pennyos.in_scope(workspace_id));
GRANT SELECT,INSERT,DELETE,UPDATE (version,definition) ON pennyos.transaction_rules TO pennyos_runtime;
ALTER TABLE pennyos.activity ADD COLUMN rule_result jsonb;
GRANT UPDATE (rule_result) ON pennyos.activity TO pennyos_runtime;

COMMIT;

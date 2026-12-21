BEGIN;

ALTER TABLE pennyos.workspaces DROP CONSTRAINT workspaces_owner_id_key,
    ADD COLUMN name text NOT NULL DEFAULT 'Personal' CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT clock_timestamp();
CREATE UNIQUE INDEX workspace_name ON pennyos.workspaces (owner_id, lower(name));

-- The picker can read the owner's workspace metadata before selecting a
-- workspace. All writes still require a transaction-local workspace ID.
CREATE POLICY workspace_picker ON pennyos.workspaces FOR SELECT USING (
    owner_id::text = current_setting('pennyos.user_id', true) AND EXISTS (
        SELECT FROM pennyos.memberships m WHERE m.workspace_id = id
            AND m.user_id = owner_id AND m.revoked_at IS NULL
    )
);

COMMIT;

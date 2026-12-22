BEGIN;

-- Each view combination can plan independently. A Household or Business
-- plan must not appear when its context is deselected or disabled.
CREATE TABLE pennyos.workspace_plans (
    workspace_id uuid NOT NULL REFERENCES pennyos.workspaces(id),
    mode text NOT NULL CHECK (mode IN ('actual','fixture')),
    views text[] NOT NULL CHECK (cardinality(views) > 0),
    section text NOT NULL,
    version integer NOT NULL DEFAULT 1,
    data jsonb NOT NULL,
    PRIMARY KEY (workspace_id, mode, views, section)
);
ALTER TABLE pennyos.workspace_plans ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_plans ON pennyos.workspace_plans USING (pennyos.in_scope(workspace_id));
GRANT SELECT, INSERT, UPDATE (version, data) ON pennyos.workspace_plans TO pennyos_runtime;

COMMIT;

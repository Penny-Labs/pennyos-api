BEGIN;

CREATE TABLE pennyos.imports (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    applied_at timestamptz,
    status text NOT NULL CHECK (status IN ('invalid','preview','applied','stale')),
    counts jsonb NOT NULL,
    rows jsonb NOT NULL,
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,account_id,source_id,id),
    FOREIGN KEY (workspace_id,account_id,source_id)
        REFERENCES pennyos.account_sources(workspace_id,account_id,id),
    CHECK ((status='applied') = (applied_at IS NOT NULL))
);
CREATE INDEX recent_imports ON pennyos.imports(workspace_id,account_id,created_at DESC);

-- A stable source reference identifies the activity. A correction applies
-- across revisions and is changed only through the classification endpoint.
CREATE TABLE pennyos.activity (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    external_id text NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision>0),
    correction jsonb,
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,account_id,source_id,id),
    UNIQUE (workspace_id,account_id,source_id,external_id),
    FOREIGN KEY (workspace_id,account_id,source_id)
        REFERENCES pennyos.account_sources(workspace_id,account_id,id)
);

CREATE TABLE pennyos.activity_revisions (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    entry_id uuid NOT NULL,
    revision integer NOT NULL,
    import_id uuid,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    effective date NOT NULL,
    amount numeric(18,2) NOT NULL,
    data jsonb NOT NULL,
    original jsonb NOT NULL,
    PRIMARY KEY (workspace_id,entry_id,revision),
    FOREIGN KEY (workspace_id,account_id,source_id,entry_id)
        REFERENCES pennyos.activity(workspace_id,account_id,source_id,id),
    FOREIGN KEY (workspace_id,account_id,source_id,import_id)
        REFERENCES pennyos.imports(workspace_id,account_id,source_id,id)
);
CREATE INDEX activity_by_date ON pennyos.activity_revisions(workspace_id,account_id,effective);
ALTER TABLE pennyos.imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.activity_revisions ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_imports ON pennyos.imports USING (pennyos.in_scope(workspace_id));
CREATE POLICY scoped_activity ON pennyos.activity USING (pennyos.in_scope(workspace_id));
CREATE POLICY scoped_revisions ON pennyos.activity_revisions USING (pennyos.in_scope(workspace_id));
GRANT SELECT,INSERT ON pennyos.imports,pennyos.activity,pennyos.activity_revisions TO pennyos_runtime;
GRANT UPDATE (applied_at,status,counts,rows) ON pennyos.imports TO pennyos_runtime;
GRANT UPDATE (revision,correction) ON pennyos.activity TO pennyos_runtime;

COMMIT;

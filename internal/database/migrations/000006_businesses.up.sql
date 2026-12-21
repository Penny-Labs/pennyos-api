BEGIN;

CREATE TABLE pennyos.businesses (
    workspace_id uuid NOT NULL REFERENCES pennyos.workspaces(id),
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    mode text NOT NULL CHECK (mode IN ('actual','fixture')),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    ownership_percent numeric(7,4) CHECK (ownership_percent BETWEEN 0 AND 100),
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,id,mode)
);
CREATE UNIQUE INDEX business_name ON pennyos.businesses(workspace_id,mode,lower(name));
ALTER TABLE pennyos.businesses ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_businesses ON pennyos.businesses USING (pennyos.in_scope(workspace_id));
GRANT SELECT,INSERT ON pennyos.businesses TO pennyos_runtime;
GRANT UPDATE (name,ownership_percent) ON pennyos.businesses TO pennyos_runtime;

ALTER TABLE pennyos.accounts ADD CONSTRAINT account_business
    FOREIGN KEY (workspace_id,business_id,mode) REFERENCES pennyos.businesses(workspace_id,id,mode);
CREATE UNIQUE INDEX single_stake ON pennyos.accounts(workspace_id,business_id) WHERE kind='ownership';

COMMIT;

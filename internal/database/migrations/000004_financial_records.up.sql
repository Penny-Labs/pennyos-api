BEGIN;

-- All financial tables use the selected workspace and a current membership.
-- The API sets both context variables locally inside the transaction.
CREATE FUNCTION pennyos.in_scope(workspace uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT workspace::text = current_setting('pennyos.workspace_id', true)
       AND EXISTS (SELECT FROM pennyos.memberships
                   WHERE workspace_id = workspace AND revoked_at IS NULL
                   AND user_id::text = current_setting('pennyos.user_id', true))
$$;

CREATE TABLE pennyos.accounts (
    workspace_id uuid NOT NULL REFERENCES pennyos.workspaces(id),
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    mode text NOT NULL CHECK (mode IN ('actual','fixture')),
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    kind text NOT NULL CHECK (kind IN ('bank','card','loan','brokerage','retirement','hsa',
                                       'asset','property','liability','ownership')),
    currency text NOT NULL CHECK (currency IN ('USD','CAD','EUR','GBP','AUD','CHF')),
    owner text NOT NULL CHECK (owner IN ('personal','joint','household','business')),
    business_id uuid,
    included boolean NOT NULL,
    embedded_in uuid,
    method text NOT NULL CHECK (method IN ('reported','components')),
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,id,mode),
    FOREIGN KEY (workspace_id,embedded_in,mode) REFERENCES pennyos.accounts(workspace_id,id,mode),
    CHECK ((business_id IS NOT NULL) = (owner='business' OR kind='ownership')),
    CHECK (kind<>'ownership' OR owner='personal'),
    CHECK (method='reported' OR kind IN ('brokerage','retirement','hsa')),
    CHECK (embedded_in IS NULL OR kind IN ('loan','card','liability'))
);

CREATE TABLE pennyos.account_sources (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    mode text NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    label text NOT NULL,
    reference text NOT NULL,
    verified boolean NOT NULL,
    fields text[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (workspace_id,account_id,id),
    FOREIGN KEY (workspace_id,account_id,mode) REFERENCES pennyos.accounts(workspace_id,id,mode),
    CHECK (verified OR cardinality(fields)=0),
    CHECK (fields <@ ARRAY['balance','holdings','basis','activity'])
);
CREATE UNIQUE INDEX source_identity ON pennyos.account_sources (workspace_id,mode,lower(label),reference);
CREATE UNIQUE INDEX balance_authority ON pennyos.account_sources(workspace_id,account_id) WHERE 'balance'=ANY(fields);
CREATE UNIQUE INDEX holdings_authority ON pennyos.account_sources(workspace_id,account_id) WHERE 'holdings'=ANY(fields);
CREATE UNIQUE INDEX basis_authority ON pennyos.account_sources(workspace_id,account_id) WHERE 'basis'=ANY(fields);
CREATE UNIQUE INDEX activity_authority ON pennyos.account_sources(workspace_id,account_id) WHERE 'activity'=ANY(fields);

-- Preserve corrections as separate observations, including explicit unknowns.
CREATE TABLE pennyos.valuations (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    effective date NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    amount numeric(18,2),
    id bigint GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (workspace_id,id),
    FOREIGN KEY (workspace_id,account_id,source_id)
        REFERENCES pennyos.account_sources(workspace_id,account_id,id)
);
CREATE INDEX dated_values ON pennyos.valuations(workspace_id,account_id,source_id,effective DESC,id DESC);

-- A statement is a complete dated list. An empty array means known empty.
CREATE TABLE pennyos.position_statements (
    workspace_id uuid NOT NULL,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    effective date NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    positions jsonb NOT NULL CHECK (jsonb_typeof(positions)='array'),
    id bigint GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (workspace_id,id),
    FOREIGN KEY (workspace_id,account_id,source_id)
        REFERENCES pennyos.account_sources(workspace_id,account_id,id)
);
CREATE INDEX dated_positions ON pennyos.position_statements(workspace_id,account_id,source_id,effective DESC,id DESC);

ALTER TABLE pennyos.accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.account_sources ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.valuations ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.position_statements ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_accounts ON pennyos.accounts USING (pennyos.in_scope(workspace_id));
CREATE POLICY scoped_sources ON pennyos.account_sources USING (pennyos.in_scope(workspace_id));
CREATE POLICY scoped_values ON pennyos.valuations USING (pennyos.in_scope(workspace_id));
CREATE POLICY scoped_positions ON pennyos.position_statements USING (pennyos.in_scope(workspace_id));

GRANT SELECT, INSERT ON pennyos.accounts, pennyos.account_sources, pennyos.valuations,
    pennyos.position_statements TO pennyos_runtime;
GRANT UPDATE (name,owner,business_id,included,embedded_in,method) ON pennyos.accounts TO pennyos_runtime;
GRANT UPDATE (verified,fields) ON pennyos.account_sources TO pennyos_runtime;

COMMIT;

BEGIN;

-- Keep the header and its counts in imports. Previously saved jobs can still
-- be read from their inline array, so upgrades need no historical rewrite.
CREATE TABLE pennyos.import_rows (
    workspace_id uuid NOT NULL,
    import_id uuid NOT NULL,
    position bigint NOT NULL CHECK (position >= 0),
    decision jsonb NOT NULL,
    PRIMARY KEY (workspace_id,import_id,position),
    FOREIGN KEY (workspace_id,import_id) REFERENCES pennyos.imports(workspace_id,id)
);
CREATE INDEX import_errors_first ON pennyos.import_rows
    (workspace_id,import_id,((decision->>'action') = 'error') DESC,position);
ALTER TABLE pennyos.import_rows ENABLE ROW LEVEL SECURITY;
CREATE POLICY scoped_import_rows ON pennyos.import_rows USING (pennyos.in_scope(workspace_id));
GRANT SELECT,INSERT ON pennyos.import_rows TO pennyos_runtime;

-- A temporary upload may contain other accounts and unmapped columns.
-- Keep it out of the write-ahead log. Loss of a draft on failover is safe.
CREATE UNLOGGED TABLE pennyos.import_uploads (
    workspace_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL DEFAULT current_setting('pennyos.user_id')::uuid,
    account_id uuid NOT NULL,
    source_id uuid NOT NULL,
    parts bigint NOT NULL DEFAULT 0 CHECK (parts >= 0),
    complete boolean NOT NULL DEFAULT false,
    expires_at timestamptz NOT NULL DEFAULT now() + interval '1 hour',
    PRIMARY KEY (workspace_id,id),
    FOREIGN KEY (workspace_id,account_id,source_id)
        REFERENCES pennyos.account_sources(workspace_id,account_id,id)
);
CREATE INDEX upload_expiry ON pennyos.import_uploads(expires_at);
CREATE UNLOGGED TABLE pennyos.import_parts (
    workspace_id uuid NOT NULL,
    upload_id uuid NOT NULL,
    part bigint NOT NULL CHECK (part >= 0),
    content text NOT NULL,
    PRIMARY KEY (workspace_id,upload_id,part),
    FOREIGN KEY (workspace_id,upload_id) REFERENCES pennyos.import_uploads(workspace_id,id) ON DELETE CASCADE
);
ALTER TABLE pennyos.import_uploads ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.import_parts ENABLE ROW LEVEL SECURITY;
CREATE POLICY own_uploads ON pennyos.import_uploads USING (
    pennyos.in_scope(workspace_id) AND user_id::text = current_setting('pennyos.user_id',true)
);
CREATE POLICY own_upload_parts ON pennyos.import_parts USING (
    EXISTS (SELECT FROM pennyos.import_uploads u
            WHERE u.workspace_id = import_parts.workspace_id AND u.id = import_parts.upload_id)
);
GRANT SELECT,INSERT,DELETE ON pennyos.import_uploads TO pennyos_runtime;
GRANT UPDATE (parts,complete,expires_at) ON pennyos.import_uploads TO pennyos_runtime;
GRANT SELECT,INSERT ON pennyos.import_parts TO pennyos_runtime;

-- A closed tab cannot discard its draft. Allow the server to collect expired
-- uploads across workspaces without granting it access to their contents.
CREATE FUNCTION pennyos.expire_import_uploads() RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    DELETE FROM pennyos.import_uploads WHERE expires_at <= now()
$$;
REVOKE ALL ON FUNCTION pennyos.expire_import_uploads() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pennyos.expire_import_uploads() TO pennyos_runtime;

COMMIT;

BEGIN;

CREATE TABLE pennyos.users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL UNIQUE,
    password_hash bytea,
    totp_secret bytea,
    totp_counter bigint NOT NULL DEFAULT -1,
    active boolean NOT NULL DEFAULT false
);

CREATE TABLE pennyos.auth_flows (
    token_hash bytea PRIMARY KEY,
    kind text NOT NULL,
    user_id uuid REFERENCES pennyos.users (id) ON DELETE CASCADE,
    details bytea,
    CHECK ((kind = 'passkey-login') = (user_id IS NULL)),
    expires_at timestamptz NOT NULL
);
CREATE INDEX auth_flows_expiry ON pennyos.auth_flows (expires_at);
CREATE INDEX auth_flows_user ON pennyos.auth_flows (user_id);

CREATE TABLE pennyos.sessions (
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES pennyos.users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    fresh_until timestamptz NOT NULL
);
CREATE INDEX sessions_user ON pennyos.sessions (user_id);
CREATE INDEX sessions_expiry ON pennyos.sessions (expires_at);

CREATE TABLE pennyos.auth_attempts (
    bucket text PRIMARY KEY,
    attempts int NOT NULL,
    resets_at timestamptz NOT NULL
);
CREATE INDEX auth_attempts_expiry ON pennyos.auth_attempts (resets_at);

CREATE TABLE pennyos.recovery_codes (
    user_id uuid NOT NULL REFERENCES pennyos.users (id) ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

CREATE TABLE pennyos.passkeys (
    id bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES pennyos.users (id) ON DELETE CASCADE,
    credential jsonb NOT NULL
);
CREATE INDEX passkeys_user ON pennyos.passkeys (user_id);

CREATE TABLE pennyos.workspaces (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL UNIQUE REFERENCES pennyos.users (id),
    household boolean NOT NULL DEFAULT false,
    business boolean NOT NULL DEFAULT false,
    UNIQUE (id, owner_id)
);

CREATE TABLE pennyos.memberships (
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL,
    revoked_at timestamptz,
    PRIMARY KEY (workspace_id, user_id),
    FOREIGN KEY (workspace_id, user_id) REFERENCES pennyos.workspaces (id, owner_id)
);
CREATE INDEX memberships_user ON pennyos.memberships (user_id);

CREATE TABLE pennyos.connections (
    workspace_id uuid NOT NULL REFERENCES pennyos.workspaces (id),
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    label text NOT NULL,
    revoked_at timestamptz,
    PRIMARY KEY (workspace_id, id)
);

CREATE TABLE pennyos.connection_credentials (
    workspace_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    ciphertext bytea NOT NULL,
    PRIMARY KEY (workspace_id, connection_id),
    FOREIGN KEY (workspace_id, connection_id) REFERENCES pennyos.connections (workspace_id, id)
);

ALTER TABLE pennyos.workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE pennyos.connection_credentials ENABLE ROW LEVEL SECURITY;

CREATE POLICY workspace_scope ON pennyos.workspaces USING (
    id::text = current_setting('pennyos.workspace_id', true)
    AND owner_id::text = current_setting('pennyos.user_id', true)
);
CREATE POLICY membership_scope ON pennyos.memberships USING (
    user_id::text = current_setting('pennyos.user_id', true)
) WITH CHECK (
    user_id::text = current_setting('pennyos.user_id', true)
    AND workspace_id::text = current_setting('pennyos.workspace_id', true)
);
CREATE POLICY connection_scope ON pennyos.connections USING (
    workspace_id::text = current_setting('pennyos.workspace_id', true)
);
CREATE POLICY connection_secret_scope ON pennyos.connection_credentials USING (
    workspace_id::text = current_setting('pennyos.workspace_id', true)
);

GRANT USAGE ON SCHEMA pennyos TO pennyos_runtime;
GRANT SELECT ON public.pennyos_schema_migrations TO pennyos_runtime;
GRANT SELECT, INSERT, UPDATE ON pennyos.users TO pennyos_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON pennyos.sessions, pennyos.auth_flows,
    pennyos.auth_attempts, pennyos.recovery_codes, pennyos.passkeys TO pennyos_runtime;
GRANT SELECT, INSERT ON pennyos.memberships, pennyos.workspaces TO pennyos_runtime;
GRANT UPDATE (household, business) ON pennyos.workspaces TO pennyos_runtime;
GRANT SELECT, INSERT ON pennyos.connections TO pennyos_runtime;
GRANT UPDATE (revoked_at) ON pennyos.connections TO pennyos_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON pennyos.connection_credentials TO pennyos_runtime;

COMMIT;

CREATE TABLE IF NOT EXISTS tenants (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    name TEXT NOT NULL,
    plan TEXT NOT NULL,
    retention_days INTEGER NOT NULL CHECK (retention_days > 0),
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT tenants_tenant_self CHECK (tenant_id = id)
);

CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    email TEXT NOT NULL,
    role TEXT NOT NULL,
    idp_subject TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, email)
);

CREATE TABLE IF NOT EXISTS endpoints (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    user_id UUID REFERENCES users (id),
    team_id TEXT NOT NULL DEFAULT '',
    hostname TEXT NOT NULL,
    os TEXT NOT NULL,
    endpoint_version TEXT NOT NULL,
    enrolled_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, hostname)
);

CREATE TABLE IF NOT EXISTS harness_instances (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    family TEXT NOT NULL,
    version TEXT NOT NULL,
    config_hash TEXT NOT NULL,
    discovered_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, endpoint_id, family)
);

CREATE TABLE IF NOT EXISTS policies (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    name TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, name)
);

CREATE TABLE IF NOT EXISTS policy_versions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    policy_id UUID NOT NULL REFERENCES policies (id),
    version INTEGER NOT NULL CHECK (version >= 1),
    document TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (policy_id, version),
    CONSTRAINT policy_versions_document_json CHECK (document::jsonb IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS policy_assignments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    policy_id UUID NOT NULL REFERENCES policies (id),
    version INTEGER NOT NULL CHECK (version >= 1),
    scope TEXT NOT NULL CHECK (scope IN ('tenant', 'user', 'team', 'endpoint')),
    scope_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, policy_id, scope, scope_id)
);

CREATE TABLE IF NOT EXISTS policy_pushes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    assignment_id UUID NOT NULL REFERENCES policy_assignments (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    version INTEGER NOT NULL CHECK (version >= 1),
    pushed_at TIMESTAMPTZ NOT NULL,
    acked_at TIMESTAMPTZ,
    UNIQUE (assignment_id, endpoint_id, version)
);

CREATE TABLE IF NOT EXISTS audit_log (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    chain_seq BIGINT NOT NULL CHECK (chain_seq >= 1),
    ts TIMESTAMPTZ NOT NULL,
    ts_unix_nano BIGINT NOT NULL,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    payload_canon TEXT NOT NULL,
    prev_hash BYTEA NOT NULL,
    hash BYTEA NOT NULL,
    UNIQUE (tenant_id, chain_seq),
    CHECK (octet_length(prev_hash) = 32),
    CHECK (octet_length(hash) = 32),
    CONSTRAINT audit_log_payload_json CHECK (payload_canon::jsonb IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS audit_log_tenant_seq ON audit_log (tenant_id, chain_seq);
CREATE INDEX IF NOT EXISTS policy_pushes_unacked ON policy_pushes (tenant_id) WHERE acked_at IS NULL;

CREATE OR REPLACE FUNCTION governance_tenant_id() RETURNS uuid
LANGUAGE sql STABLE AS $$
    SELECT NULLIF(current_setting('app.tenant_id', true), '')::uuid
$$;

CREATE OR REPLACE FUNCTION governance_reject_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'append-only' USING ERRCODE = '55000';
END;
$$;

DROP TRIGGER IF EXISTS audit_log_append_only ON audit_log;
CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION governance_reject_mutation();

DROP TRIGGER IF EXISTS policy_versions_immutable ON policy_versions;
CREATE TRIGGER policy_versions_immutable
    BEFORE UPDATE OR DELETE ON policy_versions
    FOR EACH ROW EXECUTE FUNCTION governance_reject_mutation();

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'tenants', 'users', 'endpoints', 'harness_instances', 'policies',
        'policy_versions', 'policy_assignments', 'policy_pushes', 'audit_log'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I USING (tenant_id = governance_tenant_id()) WITH CHECK (tenant_id = governance_tenant_id())',
            t
        );
    END LOOP;
END $$;

GRANT USAGE ON SCHEMA public TO __APP_ROLE__;
GRANT SELECT, INSERT ON TABLE
    tenants, users, endpoints, harness_instances, policies, policy_versions,
    policy_assignments, policy_pushes, audit_log
    TO __APP_ROLE__;
GRANT UPDATE ON TABLE endpoints, harness_instances, policy_assignments, policy_pushes TO __APP_ROLE__;
REVOKE UPDATE, DELETE, TRUNCATE, TRIGGER ON TABLE audit_log, policy_versions FROM __APP_ROLE__;

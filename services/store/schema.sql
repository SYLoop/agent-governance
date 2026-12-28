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

CREATE TABLE IF NOT EXISTS harness_sessions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    family TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('running', 'killed')),
    end_reason TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS kill_switches (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    scope TEXT NOT NULL CHECK (scope IN ('tenant', 'team', 'endpoint', 'session')),
    scope_id TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL,
    issued_at TIMESTAMPTZ NOT NULL,
    released_at TIMESTAMPTZ,
    released_by TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS kill_switches_one_active
    ON kill_switches (tenant_id, scope, scope_id)
    WHERE released_at IS NULL;

-- Existing databases keep the original check until it is replaced.
ALTER TABLE kill_switches DROP CONSTRAINT IF EXISTS kill_switches_scope_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_scope_check
    CHECK (scope IN ('tenant', 'team', 'endpoint', 'session'));

CREATE TABLE IF NOT EXISTS kill_deliveries (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    command_id UUID NOT NULL REFERENCES kill_switches (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    issued_at TIMESTAMPTZ NOT NULL,
    stopped_at TIMESTAMPTZ,
    acked_at TIMESTAMPTZ,
    stopped_sessions TEXT NOT NULL DEFAULT '[]',
    UNIQUE (command_id, endpoint_id),
    CONSTRAINT kill_deliveries_stopped_json CHECK (stopped_sessions::jsonb IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS kill_deliveries_pending
    ON kill_deliveries (tenant_id, endpoint_id)
    WHERE acked_at IS NULL;

CREATE TABLE IF NOT EXISTS session_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    session_id UUID,
    kind TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    payload TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT session_events_payload_json CHECK (payload::jsonb IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS session_events_endpoint
    ON session_events (tenant_id, endpoint_id, received_at);

CREATE TABLE IF NOT EXISTS spend_budgets (
    id TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    scope TEXT NOT NULL CHECK (scope IN ('tenant', 'team', 'user', 'endpoint', 'harness', 'model', 'repo', 'session')),
    scope_id TEXT NOT NULL DEFAULT '',
    period TEXT NOT NULL CHECK (period IN ('day', 'week', 'month')),
    cap_micros BIGINT NOT NULL CHECK (cap_micros > 0),
    warn_bps BIGINT NOT NULL CHECK (warn_bps > 0 AND warn_bps < 10000),
    warn_text TEXT NOT NULL,
    CHECK (id <> '')
);

CREATE INDEX IF NOT EXISTS spend_budgets_tenant
    ON spend_budgets (tenant_id, scope, scope_id, period);

CREATE TABLE IF NOT EXISTS spend_ledger (
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    event_id TEXT NOT NULL,
    team_id TEXT NOT NULL DEFAULT '',
    user_id TEXT NOT NULL,
    endpoint_id TEXT NOT NULL,
    harness_id TEXT NOT NULL,
    model TEXT NOT NULL,
    session_id TEXT NOT NULL,
    repo TEXT NOT NULL DEFAULT '',
    input_tokens BIGINT NOT NULL CHECK (input_tokens >= 0),
    output_tokens BIGINT NOT NULL CHECK (output_tokens >= 0),
    cache_tokens BIGINT NOT NULL CHECK (cache_tokens >= 0),
    occurred_at TIMESTAMPTZ NOT NULL,
    occurred_at_unix_nano BIGINT NOT NULL,
    metering TEXT NOT NULL CHECK (metering IN ('api_key', 'unmetered')),
    cost_micros BIGINT NOT NULL CHECK (cost_micros >= 0),
    priced BOOLEAN NOT NULL,
    unmetered BOOLEAN NOT NULL,
    PRIMARY KEY (tenant_id, event_id),
    CHECK (event_id <> '')
);

CREATE INDEX IF NOT EXISTS spend_ledger_tenant_occurred
    ON spend_ledger (tenant_id, occurred_at_unix_nano);

CREATE TABLE IF NOT EXISTS spend_periods (
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    budget_id TEXT NOT NULL REFERENCES spend_budgets (id),
    period_start_unix_nano BIGINT NOT NULL,
    warned BOOLEAN NOT NULL DEFAULT false,
    hold_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, budget_id, period_start_unix_nano)
);

CREATE TABLE IF NOT EXISTS spend_high_water (
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    budget_id TEXT NOT NULL REFERENCES spend_budgets (id),
    period_start_unix_nano BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, budget_id)
);

CREATE TABLE IF NOT EXISTS spend_holds (
    id TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    budget_id TEXT NOT NULL REFERENCES spend_budgets (id),
    period_start_unix_nano BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS spend_holds_tenant
    ON spend_holds (tenant_id, budget_id);

CREATE TABLE IF NOT EXISTS spend_overrides (
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    budget_id TEXT NOT NULL REFERENCES spend_budgets (id),
    period_start_unix_nano BIGINT NOT NULL,
    id TEXT NOT NULL,
    period_end_unix_nano BIGINT NOT NULL,
    granted_by TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    granted_at TIMESTAMPTZ NOT NULL,
    granted_at_unix_nano BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, budget_id, period_start_unix_nano)
);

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

DROP TRIGGER IF EXISTS spend_ledger_append_only ON spend_ledger;
CREATE TRIGGER spend_ledger_append_only
    BEFORE UPDATE OR DELETE ON spend_ledger
    FOR EACH ROW EXECUTE FUNCTION governance_reject_mutation();

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'tenants', 'users', 'endpoints', 'harness_instances', 'policies',
        'policy_versions', 'policy_assignments', 'policy_pushes', 'audit_log',
        'harness_sessions', 'kill_switches', 'kill_deliveries', 'session_events',
        'spend_budgets', 'spend_ledger', 'spend_periods', 'spend_high_water',
        'spend_holds', 'spend_overrides'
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
    policy_assignments, policy_pushes, audit_log,
    harness_sessions, kill_switches, kill_deliveries, session_events,
    spend_budgets, spend_ledger, spend_periods, spend_high_water,
    spend_holds, spend_overrides
    TO __APP_ROLE__;
GRANT UPDATE ON TABLE endpoints, harness_instances, policy_assignments, policy_pushes,
    harness_sessions, kill_switches, kill_deliveries,
    spend_budgets, spend_periods, spend_high_water TO __APP_ROLE__;
REVOKE UPDATE, DELETE, TRUNCATE, TRIGGER ON TABLE audit_log, policy_versions, spend_ledger FROM __APP_ROLE__;

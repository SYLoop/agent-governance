CREATE TABLE IF NOT EXISTS enrolment_tokens (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    token_hash BYTEA NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    CHECK (octet_length(token_hash) = 32)
);

CREATE TABLE IF NOT EXISTS endpoint_certs (
    serial TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants (id),
    endpoint_id UUID NOT NULL REFERENCES endpoints (id),
    not_before TIMESTAMPTZ NOT NULL,
    not_after TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    CHECK (char_length(serial) BETWEEN 8 AND 128),
    CHECK (serial ~ '^[0-9a-f]+$')
);

CREATE INDEX IF NOT EXISTS endpoint_certs_endpoint ON endpoint_certs (tenant_id, endpoint_id);

ALTER TABLE enrolment_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE enrolment_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE endpoint_certs ENABLE ROW LEVEL SECURITY;
ALTER TABLE endpoint_certs FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation ON enrolment_tokens;
CREATE POLICY tenant_isolation ON enrolment_tokens
    USING (tenant_id = governance_tenant_id())
    WITH CHECK (tenant_id = governance_tenant_id());

DROP POLICY IF EXISTS tenant_isolation ON endpoint_certs;
CREATE POLICY tenant_isolation ON endpoint_certs
    USING (tenant_id = governance_tenant_id())
    WITH CHECK (tenant_id = governance_tenant_id());

-- The endpoint presents a token and does not yet know its tenant, so this
-- lookup cannot run under row level security. The function owner is the
-- migration role. It returns a row only for the hash the caller presents.
CREATE OR REPLACE FUNCTION governance_consume_enrolment_token(p_hash bytea, p_now timestamptz)
RETURNS TABLE(out_status text, out_token_id uuid, out_tenant_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    rec enrolment_tokens%ROWTYPE;
BEGIN
    SELECT * INTO rec FROM enrolment_tokens WHERE token_hash = p_hash FOR UPDATE;
    IF NOT FOUND THEN
        out_status := 'invalid';
        RETURN NEXT;
        RETURN;
    END IF;
    out_token_id := rec.id;
    out_tenant_id := rec.tenant_id;
    IF rec.used_at IS NOT NULL THEN
        out_status := 'used';
        RETURN NEXT;
        RETURN;
    END IF;
    IF rec.expires_at <= p_now THEN
        out_status := 'expired';
        RETURN NEXT;
        RETURN;
    END IF;
    UPDATE enrolment_tokens SET used_at = p_now WHERE id = rec.id AND used_at IS NULL;
    out_status := 'ok';
    RETURN NEXT;
END;
$$;

REVOKE ALL ON FUNCTION governance_consume_enrolment_token(bytea, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION governance_consume_enrolment_token(bytea, timestamptz) TO __APP_ROLE__;

GRANT SELECT, INSERT ON TABLE enrolment_tokens, endpoint_certs TO __APP_ROLE__;
GRANT UPDATE (revoked_at) ON TABLE endpoint_certs TO __APP_ROLE__;

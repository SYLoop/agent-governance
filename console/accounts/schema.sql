CREATE TABLE IF NOT EXISTS console_accounts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    email TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    idp_subject TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);

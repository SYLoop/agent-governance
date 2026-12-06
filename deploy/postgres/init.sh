#!/bin/sh
# Creates the non-superuser role the API connects as. PostgreSQL runs this
# once, on the first data directory. The password comes from the install env.
set -eu
psql -v ON_ERROR_STOP=1 -v app_password="$GOVERNANCE_APP_PASSWORD" \
	--username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'EOF'
SELECT format(
    'CREATE ROLE governance_app LOGIN PASSWORD %L NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE',
    :'app_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app')
\gexec
SELECT format(
    'ALTER ROLE governance_app WITH NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE LOGIN PASSWORD %L',
    :'app_password')
\gexec
EOF

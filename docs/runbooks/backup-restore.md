# Backup and restore

The game-day dumps `ephemeral_gameday` as the superuser named by `PGPASSFILE`, drops the database, creates it again, and restores.

```sh
pg_dump -h 127.0.0.1 -U governance -d ephemeral_gameday -Fc -f "$STATE_DIR/backup.dump"
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS ephemeral_gameday;"
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ephemeral_gameday;"
pg_restore -h 127.0.0.1 -U governance -d ephemeral_gameday --no-owner --exit-on-error "$STATE_DIR/backup.dump"
```

Passwords come from `PGPASSFILE`. They are not arguments and they are not printed. The measured dump and restore durations are in `deploy/gameday/evidence/timeline.json`.

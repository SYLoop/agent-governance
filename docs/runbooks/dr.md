# Disaster recovery

The recovery that was run is the backup-restore runbook: one database on this machine, dumped, dropped, and restored. That is a local restore, not a second site.

Not run: a second region, a DNS cutover, and restoring onto RDS. Those need the AWS account, which is the same gate as WP1b.

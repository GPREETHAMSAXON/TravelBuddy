# Backup restore drill

**Target:** lose at most 15 minutes of data (RPO) and be back within 2 hours (RTO).

**How backups work.** RDS keeps automated daily snapshots plus transaction logs, so the database can be restored to any second in the retention window (35 days in production, 7 in staging), usually up to about 5 minutes ago. Production is Multi-AZ: a failed instance or zone fails over to a standby in 1–2 minutes with no data loss. Backups are for everything else: a bad migration, a destructive bug, deleted data, a compromised account.

## Quarterly drill (January, April, July, October)

Run from a laptop with the AWS CLI signed in as an admin:

```bash
cd backend
scripts/restore_drill.sh production
```

It restores production's latest restorable point to a **new** instance (`travelbuddy-production-drill-<time>`), waits until it's available, runs `admin db-check` against it as a one-off ECS task (schema version, row counts, newest write, ledger balance), prints a summary row, and deletes the copy. Production itself is never touched. It takes 15–30 minutes and costs a few rupees of instance time.

Paste the summary row into the log below. If `db-check` failed or the restore took over an hour, open a SEV2.

### Drill log

| Date (UTC) | Env | Restore point | Restore took | RPO at start | db-check | By |
| --- | --- | --- | --- | --- | --- | --- |
| | | | | | | |

## Real recovery

For a bad migration or destroyed data. Decide on the restore time first: the last moment before the damage (from the logs, `platform.audit_log` or the deploy time).

1. **Stop writes that would be lost anyway:** scale the API to zero (`aws ecs update-service --cluster travelbuddy-production --service api --desired-count 0`) and post a status message. SOS cannot work while the API is down, so keep this short, and tell the on-call to watch for calls.
2. **Restore to a new instance** at that time:
   ```bash
   aws rds restore-db-instance-to-point-in-time --source-db-instance-identifier travelbuddy-production \
     --target-db-instance-identifier travelbuddy-production-restored --restore-time 2026-12-09T10:41:00Z \
     --db-subnet-group-name <from the source> --vpc-security-group-ids <from the source> --multi-az
   ```
   (`scripts/restore_drill.sh` shows how to read the subnet group and security groups.)
3. **Check it:** run `admin db-check` against it, as the drill does.
4. **Switch over.** Simplest and safest: rename. Rename the damaged instance to `travelbuddy-production-damaged`, then the restored one to `travelbuddy-production` (`aws rds modify-db-instance --new-db-instance-identifier ... --apply-immediately`). The endpoint hostname follows the name, so the API needs no change. Then run `terraform plan` and reconcile any differences (parameter group, monitoring, deletion protection) with `terraform apply`.
5. **Bring the API back** (`--desired-count 2`), check `/v1/ready`, and watch the dashboard.
6. **Reconcile money.** Payments between the restore point and the outage exist at Razorpay but not in the ledger. Run `POST /v1/admin/reconciliation` for the affected days and follow `payments.md`.
7. Keep the damaged instance (deletion protection on) until the incident review is done, then delete it with a final snapshot.

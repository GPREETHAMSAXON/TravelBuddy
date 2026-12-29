#!/usr/bin/env bash
# Quarterly backup restore drill (Phase 9). Proves the RDS backups restore,
# measures how long it takes (RTO) and how much would be lost (RPO), checks
# the restored data, then deletes the copy. Production is never touched: the
# restore goes to a new, separate instance.
#
#   scripts/restore_drill.sh staging
#   scripts/restore_drill.sh production                 # latest restorable time
#   scripts/restore_drill.sh production 2026-12-01T04:00:00Z
#
# Needs: AWS CLI v2 signed in with an admin role, jq. Takes 15-30 minutes.
# Record the printed summary in docs/runbooks/restore-drill.md (drill log).
set -euo pipefail

ENV=${1:?usage: restore_drill.sh staging|production [restore-time]}
case "$ENV" in staging | production) ;; *) echo "environment must be staging or production" >&2; exit 2 ;; esac
AT=${2:-latest}
export AWS_REGION=ap-south-1 AWS_PAGER=""
NAME=travelbuddy-$ENV
DRILL=$NAME-drill-$(date -u +%Y%m%d%H%M)

say() { printf '\n== %s\n' "$*"; }

say "Source instance $NAME"
SRC=$(aws rds describe-db-instances --db-instance-identifier "$NAME" --query 'DBInstances[0]')
SUBNETS=$(jq -r '.DBSubnetGroup.DBSubnetGroupName' <<<"$SRC")
SGS=$(jq -r '[.VpcSecurityGroups[].VpcSecurityGroupId] | join(" ")' <<<"$SRC")
PARAMS=$(jq -r '.DBParameterGroups[0].DBParameterGroupName' <<<"$SRC")
LATEST=$(jq -r '.LatestRestorableTime' <<<"$SRC")
echo "latest restorable time: $LATEST (now $(date -u +%FT%TZ))"
NOW_S=$(date -u +%s)
RPO_S=$(( NOW_S - $(date -u -d "$LATEST" +%s) ))
echo "RPO right now: ${RPO_S}s (target: 900 s)"

if [ "$AT" = latest ]; then
  WHEN=(--use-latest-restorable-time)
else
  WHEN=(--restore-time "$AT")
fi

cleanup() {
  if aws rds describe-db-instances --db-instance-identifier "$DRILL" >/dev/null 2>&1; then
    say "Deleting the drill copy $DRILL"
    case "$DRILL" in *-drill-*) ;; *) echo "refusing to delete $DRILL" >&2; return 1 ;; esac
    aws rds delete-db-instance --db-instance-identifier "$DRILL" \
      --skip-final-snapshot --delete-automated-backups >/dev/null
    echo "deletion started"
  fi
}
trap cleanup EXIT

say "Restoring to $DRILL ($AT)"
START=$(date -u +%s)
aws rds restore-db-instance-to-point-in-time \
  --source-db-instance-identifier "$NAME" --target-db-instance-identifier "$DRILL" "${WHEN[@]}" \
  --db-instance-class db.t4g.medium --no-multi-az --no-publicly-accessible \
  --db-subnet-group-name "$SUBNETS" --vpc-security-group-ids $SGS --db-parameter-group-name "$PARAMS" \
  --no-deletion-protection --copy-tags-to-snapshot \
  --tags Key=purpose,Value=restore-drill Key=environment,Value="$ENV" >/dev/null
aws rds wait db-instance-available --db-instance-identifier "$DRILL"
END=$(date -u +%s)
HOST=$(aws rds describe-db-instances --db-instance-identifier "$DRILL" --query 'DBInstances[0].Endpoint.Address' --output text)
echo "available after $(( (END - START) / 60 )) min: $HOST"

say "Checking the restored data (admin db-check as a one-off ECS task)"
# The restored instance keeps the source's master password as it was at the
# restore point, so the task's DB_PASSWORD secret works unless the password
# was rotated after that point.
NET=$(aws ecs describe-services --cluster "$NAME" --services api --query 'services[0].networkConfiguration' --output json)
OVERRIDES=$(jq -n --arg host "$HOST" '{containerOverrides: [{name: "admin", command: ["db-check"], environment: [{name: "DB_HOST", value: $host}]}]}')
TASK=$(aws ecs run-task --cluster "$NAME" --launch-type FARGATE --task-definition "$NAME-admin" \
  --network-configuration "$NET" --overrides "$OVERRIDES" --query 'tasks[0].taskArn' --output text)
aws ecs wait tasks-stopped --cluster "$NAME" --tasks "$TASK"
CODE=$(aws ecs describe-tasks --cluster "$NAME" --tasks "$TASK" --query 'tasks[0].containers[0].exitCode' --output text)
STREAM="admin/admin/${TASK##*/}"
aws logs get-log-events --log-group-name "/ecs/$NAME/api" --log-stream-name "$STREAM" \
  --query 'events[].message' --output text | tr '\t' '\n' || true

say "Summary (copy into the drill log)"
cat <<EOF
| Date (UTC) | Env | Restore point | Restore took | RPO at start | db-check |
| --- | --- | --- | --- | --- | --- |
| $(date -u +%F) | $ENV | $AT | $(( (END - START) / 60 )) min | ${RPO_S} s | $([ "$CODE" = 0 ] && echo ok || echo "FAILED (exit $CODE)") |
EOF
test "$CODE" = 0

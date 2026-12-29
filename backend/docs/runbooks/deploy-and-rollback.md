# Deploy and rollback runbook

## How a release reaches production

1. Merge to `main`. CI runs every check and deploys to **staging**.
2. Check staging: `curl https://api.staging.<domain>/v1/ready`, the app's main flows, and the `travelbuddy-staging-api` dashboard for errors.
3. Tag the same commit and push the tag:
   ```bash
   git tag v1.4.0 && git push origin v1.4.0
   ```
4. The **Deploy to production** job waits for a reviewer on the `production` GitHub environment. Approve it.
5. The job then, in order:
   - builds and pushes both images to the production ECR (tag = commit SHA);
   - stops if ECR's scan finds a CRITICAL vulnerability;
   - runs database migrations as a one-off task (it stops if they fail, and nothing else changes);
   - points the admin task (daily KYC purge, operator commands) at the new image;
   - deploys the API service and waits until it is stable;
   - checks `/v1/ready` on the public URL.

The service rolls: new tasks start and pass health checks before old ones stop, and capacity never drops below 100%.

## Automatic rollback

ECS rolls a deploy back by itself, to the previous task definition, when:
- new tasks keep failing their health checks (deployment circuit breaker); or
- during the deploy, the **5xx-rate** or **p95-latency** alarm fires (production).

The GitHub job then fails. Read the stopped tasks' reason in the ECS console (Cluster → Service → Deployments / Tasks → Stopped) and the logs in `/ecs/travelbuddy-production/api`.

## Manual rollback

Use this when a bad release passed its checks (a broken feature, wrong data).

1. **Find the last good revision:**
   ```bash
   aws ecs list-task-definitions --family-prefix travelbuddy-production-api --sort DESC --max-items 5
   ```
2. **Roll back:**
   ```bash
   aws ecs update-service --cluster travelbuddy-production --service api \
     --task-definition travelbuddy-production-api:<good revision>
   aws ecs wait services-stable --cluster travelbuddy-production --services api
   ```
3. **Migrations are not rolled back.** That is why every migration must be backwards compatible with the previous release: add columns before code uses them, and drop them only one release after code stops using them. Then the old code runs on the new schema. Never run `migrate down` against production. If a migration itself damaged data, treat it as an incident and use point-in-time recovery (see `restore-drill.md`, "Real recovery").
4. Write in the incident channel what was rolled back and why, then fix forward on `main`.

## Infrastructure changes (Terraform)

```bash
cd backend/infra/terraform/envs/production
terraform plan -var-file=production.tfvars -out plan.tfplan   # read every line
terraform apply plan.tfplan
```

- Apply staging first, with the same change.
- Never apply a plan that **replaces** (`-/+`) the database, the cache, the KYC bucket or the KMS key. Stop and ask.
- If the plan changes the admin task definition, the next app deploy re-points it at the current image. Until then the daily KYC purge would run the image named in `api_image_tag`, so deploy right after.

## Release checklist

- [ ] Staging has run this commit for at least an hour without new errors.
- [ ] New migrations are backwards compatible (the old release works on the new schema).
- [ ] New settings exist in production first: Terraform variables, or keys in the `travelbuddy-production/app` secret.
- [ ] Not on a Friday evening, and not during a festival weekend in Vizag.
- [ ] Someone on call is around for an hour after.

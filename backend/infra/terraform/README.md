# Infrastructure (Terraform)

Everything runs in AWS **ap-south-1 (Mumbai)** so personal data stays in India.

| Folder | What it creates | When |
| --- | --- | --- |
| `bootstrap/` | S3 bucket for Terraform state (versioned, encrypted, private) | Once per AWS account |
| `modules/stack/` | Everything an environment needs: VPC, RDS PostgreSQL 18, ElastiCache Valkey, ECR (API and AI images), ECS Fargate cluster + API service (AI assistant as a sidecar) with autoscaling, load balancer, migration and admin tasks, media and KYC buckets, GitHub OIDC deploy role, CloudWatch dashboard; optionally WAF and alarms | Phase 0–9 |
| `envs/staging/` | The stack at staging size, with test providers | Phase 0 |
| `envs/production/` | The stack Multi-AZ (database, cache, one NAT per zone), WAF, alarms to on-call email, real SMS, email, push and Razorpay live keys, 35-day point-in-time recovery | Phase 9 |

Phase 9 moved staging's resources into `modules/stack`. `envs/staging/moved.tf` tells Terraform, so an already-applied staging just shows the moves (and a few additions: autoscaling, the dashboard, log exports) in its next plan; nothing is destroyed. Check the plan says `0 to destroy` before applying.

## First-time setup for staging

You need an AWS account, the AWS CLI signed in with an admin role, Terraform 1.10 or newer, and a domain for the API.

1. **State bucket**
   ```bash
   cd backend/infra/terraform/bootstrap
   terraform init
   terraform apply -var state_bucket=travelbuddy-tfstate-<account-id>
   ```
2. **TLS certificate.** In AWS Certificate Manager (ap-south-1), request a public certificate for e.g. `api.staging.<your-domain>` and complete DNS validation. Copy its ARN.
3. **Staging environment**
   ```bash
   cd ../envs/staging
   cp example.tfvars staging.tfvars        # fill in github_repo and acm_certificate_arn
   terraform init -backend-config="bucket=travelbuddy-tfstate-<account-id>"
   terraform apply -var-file=staging.tfvars
   ```
   RDS takes about 10 minutes. The ECS service will not become healthy yet: there is no image until CI pushes one.
4. **App secrets.** Set them once from your terminal (they never enter Terraform state). Never change `KYC_ID_HASH_SECRET` afterwards: older fingerprints would stop matching. The Razorpay values are your **test-mode** key secret and the webhook secret you choose in the Razorpay dashboard (Phase 6); `AI_INTERNAL_TOKEN` is shared by the API and its AI sidecar (Phase 8).
   ```bash
   aws secretsmanager put-secret-value --region ap-south-1 \
     --secret-id travelbuddy-staging/app \
     --secret-string "{\"JWT_SIGNING_KEY\":\"$(openssl rand -base64 32)\",\"OTP_SECRET\":\"$(openssl rand -base64 32)\",\"KYC_ID_HASH_SECRET\":\"$(openssl rand -base64 32)\",\"RAZORPAY_KEY_SECRET\":\"<test key secret>\",\"RAZORPAY_WEBHOOK_SECRET\":\"<webhook secret>\",\"AI_INTERNAL_TOKEN\":\"$(openssl rand -hex 32)\"}"
   ```
   Optional keys, each read only when its setting asks for it: `FCM_CREDENTIALS_JSON` (`push_provider = "fcm"`), `MSG91_AUTH_KEY` (`sos_sms_provider = "msg91"`), `ANTHROPIC_API_KEY` (`llm_provider = "anthropic"`), `VOYAGE_API_KEY` (`embed_provider = "voyage"`). To add one later, read the secret, add the key, and put the whole JSON back.
5. **DNS.** Point `api.staging.<your-domain>` at the `alb_dns_name` output.
6. **GitHub.** Create an environment called `staging` in the repository settings, then add the three `github_variables` outputs as repository variables. The next push to `main` that touches `backend/` builds the image, runs migrations as a one-off ECS task, and deploys.
7. **Check:** `curl https://api.staging.<your-domain>/v1/ready` returns `{"status":"ready","checks":{"database":"ok"}}`.

## Production

Same steps as staging, in `envs/production` with `production.tfvars` (copy `example.tfvars`). Differences:

- **Use a separate AWS account** if you can. If production shares staging's account, set `create_github_oidc_provider = false` (the GitHub OIDC provider is one per account).
- The app secret is `travelbuddy-production/app` and needs every key from day one, because production refuses log-only providers: `JWT_SIGNING_KEY`, `OTP_SECRET`, `KYC_ID_HASH_SECRET` (new values, never staging's), `RAZORPAY_KEY_SECRET` and `RAZORPAY_WEBHOOK_SECRET` (live), `AI_INTERNAL_TOKEN`, `MSG91_AUTH_KEY`, `SMTP_PASSWORD` (Amazon SES SMTP), `FCM_CREDENTIALS_JSON`, `ANTHROPIC_API_KEY`, `VOYAGE_API_KEY`.
- Each `alarm_emails` address receives an SNS confirmation email; alarms reach it only after the link is clicked.
- In GitHub, create the environment `production` with a **required reviewer**, and give it its own variables `AWS_DEPLOY_ROLE_ARN`, `ECS_CLUSTER`, `ECS_API_SERVICE` (from `github_variables`) and `API_PUBLIC_URL`. Environment variables override the repository ones staging uses. Releases deploy when you push a `v*` tag (`docs/runbooks/deploy-and-rollback.md`).
- Start the WAF in count mode (`waf_count_only = true`) for the first days, then switch it to blocking.
- The full launch sequence is in `backend/docs/launch-checklist.md`.

## Cost notes

The biggest fixed costs are the NAT gateways, the load balancer and RDS (production's Multi-AZ doubles the database). To pause staging, scale the service to zero (`aws ecs update-service --cluster travelbuddy-staging --service api --desired-count 0`; autoscaling's minimum follows `api_desired_count`, so set that to 0 too) and stop the RDS instance; do not destroy it (deletion protection is on).

## Rules

- Never edit infrastructure by hand in the console; change the `.tf` files and apply.
- `*.tfvars` and state files are git-ignored. Do not commit them.
- CI runs `terraform fmt -check` and `terraform validate` (staging, production, bootstrap) on every pull request.

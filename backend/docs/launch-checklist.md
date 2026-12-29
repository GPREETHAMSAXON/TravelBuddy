# Launch checklist: Visakhapatnam

Exit criterion of the master plan: **TravelBuddy live in Visakhapatnam**. Tick top to bottom; each block depends on the ones above it. Owner "eng" means it can be done from this repo; the rest needs a person, an account or a contract.

## 1. Accounts and contracts (weeks before)

- [ ] Separate AWS account for production (recommended), Business support plan.
- [ ] Domain, and ACM certificate for `api.<domain>` in ap-south-1.
- [ ] Razorpay: KYC done, **live** keys, Route enabled, webhook added for production.
- [ ] MSG91: DLT entity and templates approved (sign-in code, SOS alert, all-clear).
- [ ] Amazon SES: domain verified with DKIM, out of the sandbox, SMTP credentials created.
- [ ] Firebase project for production push; service-account key.
- [ ] Anthropic (and Voyage) production keys with spend limits.
- [ ] Data processing agreements with each processor (`docs/compliance/dpdp-checklist.md`).
- [ ] Lawyer has reviewed: terms, privacy notice, consent text, breach runbook, retention schedule.

## 2. Production infrastructure (eng)

- [ ] `terraform apply` in `backend/infra/terraform/envs/production` (README there; about 20 minutes, mostly RDS Multi-AZ).
- [ ] App secret `travelbuddy-production/app` filled: `JWT_SIGNING_KEY`, `OTP_SECRET`, `KYC_ID_HASH_SECRET` (fresh, never reused from staging), `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET`, `AI_INTERNAL_TOKEN`, `MSG91_AUTH_KEY`, `SMTP_PASSWORD`, `FCM_CREDENTIALS_JSON`, `ANTHROPIC_API_KEY`, `VOYAGE_API_KEY`.
- [ ] Every `alarm_emails` address clicked the SNS confirmation link.
- [ ] GitHub environment `production`: required reviewer set; variables `AWS_DEPLOY_ROLE_ARN`, `ECS_CLUSTER`, `ECS_API_SERVICE` from the Terraform outputs, and `API_PUBLIC_URL`.
- [ ] DNS `api.<domain>` → `alb_dns_name`.
- [ ] First release: tag `v1.0.0`, approve, `/v1/ready` is green.
- [ ] Seed Visakhapatnam's catalog (places, experiences, fare rates) and check it in the app.
- [ ] First admin: `admin grant-admin <email>` as a one-off ECS task, then turn on two-factor at once (`POST /v1/me/mfa/totp`). Repeat for each reviewer.

## 3. Proof (eng + testers)

- [ ] Load test on staging passes (`docs/load-test.md`): 200 requests/s for 10 minutes, p95 under 300 ms, errors under 1%.
- [ ] Penetration test done (`docs/compliance/pentest-scope.md`), no open critical or high findings.
- [ ] Restore drill on production passes (`scripts/restore_drill.sh production`), logged.
- [ ] End-to-end on production with real money: a team member books a team-member buddy, pays ₹50 live, chats, completes, reviews; refund one booking; next morning's reconciliation says `ok`.
- [ ] SOS on production with real phones: alert SMS arrives in under 10 s, the tracking link works, an admin acknowledges and resolves, the all-clear arrives.
- [ ] Assistant eval set run with the production model (`python -m evals.run`), scores at or above the scripted baseline.
- [ ] WAF in count mode for the first days (`waf_count_only = true`); check sampled requests, then switch to block.

## 4. People and process

- [ ] On-call rota filled for the first four weeks (`docs/runbooks/on-call.md`), every person has done a staging SOS drill.
- [ ] Every reviewer has read `sos.md` and handled a staging KYC case.
- [ ] Support inbox and grievance contact live and published.
- [ ] First 20–30 buddies onboarded and verified before travellers are invited (no empty search results on day one).

## 5. App stores (Saxon)

- [ ] App points at `https://api.<domain>`; release build with certificate checks; no debug logging.
- [ ] Play Store: Data safety form matches the privacy notice (location, photos, identity documents, phone, payments); content rating; target API level current.
- [ ] App Store: privacy nutrition labels; location usage strings explain SOS; review notes with a demo traveller account and how SOS works.
- [ ] Staged rollout: Play 10% → 50% → 100% over a week; watch crash rate and the API dashboard at each step.

## 6. Launch day

- [ ] Freeze deploys from 24 hours before to 48 hours after, except fixes.
- [ ] Primary and secondary on call, both reachable.
- [ ] Dashboard open; alarms quiet; reconciliation `ok`.
- [ ] Announce.

## First week after

- [ ] Daily: reconciliation, KYC queue under 24 hours, SOS incidents reviewed, assistant thumbs-down read.
- [ ] Day 3: WAF from count to block.
- [ ] Day 7: review metrics against targets (99.9% availability, p95 under 300 ms, SOS under 10 s) and write down what to change.

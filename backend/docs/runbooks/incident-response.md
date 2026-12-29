# Incident response runbook

For whoever is on call (see `on-call.md`). An incident is anything that stops people using TravelBuddy, loses or exposes data, or moves money wrongly. **A live SOS is never an incident to queue: `sos.md` comes first, always.**

## Severity

| Level | Examples | Respond |
| --- | --- | --- |
| **SEV1** | API down or 5xx over 5%; SOS alerts not sending; payments charged but bookings not confirmed; any suspected data breach | Now, day or night. Pull in a second person. |
| **SEV2** | One feature broken (chat, search, assistant, push); p95 latency alarm; reconciliation mismatch | Within 30 minutes in waking hours (08:00–23:00 IST), else first thing. |
| **SEV3** | Cosmetic or single-user problems | Next working day, as a GitHub issue. |

A suspected breach is always SEV1 and also follows `breach-response.md` (it has legal deadlines).

## First 15 minutes

1. **Acknowledge** the alarm email or page, and post in the incident channel: *"Investigating <alarm>, <your name>, <time IST>"*.
2. **Look at the dashboard** `travelbuddy-production-api` (CloudWatch → Dashboards): requests and 5xx, p95 latency, SOS delay, ECS and database CPU.
3. **Was there a deploy in the last hour?** (GitHub Actions → backend → latest production run, or the ECS service's Deployments tab.) If yes and the timing fits, **roll back first, investigate after** (`deploy-and-rollback.md`).
4. **Read the logs** (CloudWatch Logs Insights, log group `/ecs/travelbuddy-production/api`):
   ```
   fields @timestamp, level, msg, error, route, status, request_id
   | filter level = "ERROR" or status >= 500
   | sort @timestamp desc | limit 100
   ```
   Every problem response carries a `requestId`; search the logs for it as `request_id` to see that request end to end.
5. **Check dependencies:** RDS (Console → RDS → travelbuddy-production → Monitoring and Events), ElastiCache, and the vendors' status pages: Razorpay, MSG91, Firebase, Anthropic, AWS Health Dashboard (ap-south-1).

## Common situations

| Symptom | Likely cause | Action |
| --- | --- | --- |
| `/v1/ready` reports `"database": "unavailable"` | RDS failover (Multi-AZ takes 1–2 minutes) or connections exhausted | Wait 2 minutes for a failover. If connections: check `DatabaseConnections`; restart tasks one at a time (`aws ecs update-service --force-new-deployment`). |
| p95 latency alarm, CPU high | Traffic spike or a slow query | Autoscaling adds tasks within minutes. If the database is the hot spot: RDS Performance Insights → Top SQL; check `docs/load-test.md` for how the last slow queries were fixed. |
| 429s reported by many users | WAF rate rule or API limits catching a shared carrier IP | WAF → Web ACL → sampled requests. Raise `waf_rate_limit_per_5m` if it's real users. |
| Assistant failing, rest fine | Model provider outage or daily budget reached | `GET /v1/admin/assistant/stats`; see `assistant.md`. The rest of the app is unaffected (the AI sidecar is non-essential). |
| Push not arriving | FCM credentials expired or Firebase outage | Logs for `push`; the in-app notification list still works. |
| One-time codes not arriving | MSG91 down or DLT template issue | MSG91 dashboard; users can sign in with email codes or Google meanwhile. |
| Payment or ledger alarm | See `payments.md` | |

## Communicating

- In-app or social post for anything users notice for more than 15 minutes: what is affected, that you are working on it, when the next update comes. No guesses about cause.
- Buddies with trips in the next 2 hours get a direct message if bookings or chat are affected.

## Afterwards

Within 3 working days for SEV1/SEV2, write a short review in `docs/incidents/YYYY-MM-DD-<slug>.md`: timeline (IST), impact (users, money, data), root cause, what went well, and actions with owners. Blameless: about systems, not people.

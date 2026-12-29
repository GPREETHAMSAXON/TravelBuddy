# On-call rota

TravelBuddy has an SOS button, so someone must always be reachable. At launch the team is small; the rota below is written for 2–3 people and grows by adding rows.

## Who and when

| Week (Mon 09:00 IST → Mon 09:00 IST) | Primary | Secondary |
| --- | --- | --- |
| Week 1 | | |
| Week 2 | | |
| Week 3 | | |

- **Primary** answers every alarm and every SOS. **Secondary** takes over if primary hasn't acknowledged in 10 minutes, and is the second pair of hands for SEV1.
- Swap shifts in the team chat and update this table; the rota is what people read at 3 a.m.
- Nobody is primary two weeks running, and nobody is on call during their exams or travel without a swap.

## What reaches you

| Source | Channel | Expect |
| --- | --- | --- |
| SOS pressed | Push to every admin (`SOS: <name>`), repeated every 2 minutes until acknowledged | Acknowledge in under 2 minutes, `sos.md` |
| CloudWatch alarms (5xx, latency, unhealthy tasks, SOS delay or failure, reconciliation, database) | Email from SNS to the `alarm_emails` in Terraform | `incident-response.md` |
| Users | Support inbox and app-store reviews | Next working day unless it's safety |

Make the SNS emails loud: a phone mail rule that rings for sender `no-reply@sns.amazonaws.com` with "ALARM" in the subject. Every address in `alarm_emails` must click the confirmation link once, or it gets nothing.

## Before your shift

- [ ] Your admin account works, with two-factor on (`GET /v1/me/mfa`), and you can open `GET /v1/admin/sos`.
- [ ] Laptop charged, AWS CLI signed in (`aws sts get-caller-identity`), VPN or mobile data that works.
- [ ] Push notifications on for the admin app; test one with a staging SOS.
- [ ] You know the local police control room numbers (Visakhapatnam: 100 / 112).

## Handover (Monday 09:00)

Write in the team chat: open incidents, anything flaky, deploys planned this week, alarms that fired and why. Then the new primary acknowledges.

## After a night incident

Take the morning off. Fatigue makes the next incident worse.

# Personal data breach runbook

A **personal data breach** is any unauthorised processing, access, disclosure, change, loss or destruction of personal data, by accident or on purpose: a leaked database dump, an admin account used by someone else, a bug that shows one user another user's booking, an S3 object made public, a laptop with exported data lost.

TravelBuddy holds sensitive data: identity document images and fingerprints (KYC), live locations (SOS), phone numbers, chats, payment records. Treat any doubt as a breach until shown otherwise.

> This runbook is an engineering procedure, not legal advice. Have a lawyer review it, and the notification wording, before launch.

## Deadlines

| To | When | How |
| --- | --- | --- |
| **CERT-In** (cyber security incidents, under the April 2022 CERT-In directions) | **Within 6 hours** of noticing | Email `incident@cert-in.org.in` with the incident reporting form from cert-in.org.in |
| **Data Protection Board of India**: first intimation | **Without delay** after becoming aware: nature, extent, timing, location, likely impact | Through the Board's published process (DPDP Act s. 8(6), DPDP Rules 2025 r. 7) |
| **Data Protection Board**: detailed report | **Within 72 hours** of becoming aware (the Board may extend on written request) | Facts and cause, mitigation, findings about who caused it, remediation, and the notices sent to users |
| **Every affected user** | **Without delay**, in plain language | In-app notification, plus email or SMS |

Rule 7's form and manner apply from 13 May 2027, but the clock starts when we become aware, so follow it from launch. The 6-hour CERT-In clock is the first to run out.

## Hour 0–1: contain

1. **Declare SEV1** in the incident channel (`incident-response.md`). Name one **lead** (decides, keeps the timeline) and one **scribe**. Start a timeline in IST now, with every action and who did it. It becomes the reports.
2. **Stop the leak, keep the evidence.** Do not delete logs, instances or buckets.
   - Leaked or misused credentials: rotate them. Database: RDS → Modify → rotate the master secret. App secrets: put new values in `travelbuddy-production/app`, then redeploy (`aws ecs update-service --force-new-deployment`). Rotating `JWT_SIGNING_KEY` signs everyone out, which is right if tokens may be stolen.
   - Compromised admin: `POST /v1/admin/users/{id}/suspend` and `admin revoke-admin <email>` (ECS one-off admin task). Remove their IAM access.
   - Public S3 object or bucket: re-enable Block Public Access; the KYC bucket is KMS-encrypted, so also check KMS key usage in CloudTrail.
   - A bug exposing data: roll back (`deploy-and-rollback.md`) or turn the feature off.
3. **Preserve:** CloudTrail is on by default for 90 days of management events; export the relevant window. Snapshot the RDS instance (`aws rds create-db-snapshot`). Export the CloudWatch log window and the WAF sampled requests. Keep the `platform.audit_log` rows: they are append-only.

## Hour 1–6: assess and file with CERT-In

4. **Scope:** which data (categories), whose (count, and whether children or KYC data are involved), when it started and ended, how it happened, whether it is still happening.
   - `platform.audit_log` records every admin view of a KYC case (`kyc.viewed`) or SOS incident (`sos.viewed`), every data export (`privacy.exported`), and who did it.
   - Also look at `mfa.*`, `user.suspended`, `admin.granted` and KYC decisions in the same table.
5. **File with CERT-In** before hour 6, even if incomplete. Say it is preliminary.
6. **Send the first intimation to the Data Protection Board.**

## Within 72 hours

7. **Tell affected users** (in-app, plus email or SMS): what happened in plain words, which of their data, what it could mean for them, what we have done, what they should do (change password, watch for calls claiming to be TravelBuddy, contact their bank if payment data is involved), and a contact for questions.
8. **Detailed report to the Board.** Use the timeline and scope.
9. If identity documents leaked: tell the affected users which document, and point them to the issuer's guidance (for example, to report a passport leak to the Passport Seva helpline).

## Afterwards

- Write the incident review (`incident-response.md`, "Afterwards"), including the legal notices sent and their times.
- Re-run the relevant parts of the penetration test scope (`docs/compliance/pentest-scope.md`) once fixed.
- Keep everything about the breach (timeline, reports, notices) for at least as long as the records the Board may ask about.

## Contacts (fill in before launch)

| Role | Name | Phone | Email |
| --- | --- | --- | --- |
| Incident lead (founder) | | | |
| Grievance / data protection contact (published in the privacy policy) | | | |
| Lawyer | | | |
| AWS support (Business plan case) | | | |
| Razorpay account manager | | | |

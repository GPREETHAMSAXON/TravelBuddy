# DPDP checklist (Digital Personal Data Protection Act 2023, DPDP Rules 2025)

Where TravelBuddy stands against the Act and Rules, item by item. **Engineering status only: a lawyer must review this list, the privacy notice and the consent text before launch.** The Rules were notified on 13 November 2025; most operational duties (notice, security safeguards, breach intimation, retention, rights) apply from **13 May 2027**. Launching before then, build to them anyway: retrofitting is harder.

Legend: **Done** (in code and tested), **Partly**, **To do** (needs someone outside the code).

## Notice and consent

| Requirement | Status | Where |
| --- | --- | --- |
| Itemised notice before collecting: what data, for which purpose, how to withdraw, how to complain to the Board | **To do** | Privacy notice text (legal). The app must show it at sign-up; the API records which version was accepted. |
| Consent recorded with what was agreed and when | **Done** | `identity.consents` (document, version, time, IP); sign-up refuses an out-of-date version (`TERMS_VERSION`, `PRIVACY_VERSION`). Kept after account deletion as the legal record. |
| Withdraw consent as easily as giving it | **Partly** | Deleting the account withdraws everything. There is no per-purpose withdrawal because there are no optional purposes yet (no marketing). Add one with any optional processing. |
| Purpose limitation: a short, plain list of purposes | **To do** | For the notice: account and safety, matching and bookings, payments, identity verification, SOS, assistant, support. |

## Children

| Requirement | Status | Where |
| --- | --- | --- |
| No processing of children's data without verifiable parental consent | **Partly** | Traveller and buddy profiles refuse a date of birth under 18 (`underage`), and buddies are ID-checked. But an account can be created, and a traveller can book, before giving a date of birth. **To do:** an "I am 18 or older" declaration at sign-up (recorded with the consents), and the notice must say the service is for adults. |

## Data principal rights

| Right | Status | Where |
| --- | --- | --- |
| Access: a summary of the data and processing | **Done** | `GET /v1/me/export`: one JSON file with every section, secrets stripped, audited (`privacy.exported`). |
| Correction and completion | **Done** | `PATCH /v1/me`, `PUT /v1/travellers/me`, `PUT /v1/buddies/me`, emergency contacts, photo. |
| Erasure | **Done** | `DELETE /v1/me` anonymises the account and erases profiles, availability, photo, emergency contacts, wishlist, cart, notifications, assistant chats and two-factor settings in one transaction (`privacy.EraseInTx`, test `TestAccountDeletionErases`). Kept on purpose: see the retention schedule. |
| Nominate someone to act after death or incapacity | **To do** | Handle by support email at launch; document the process in the notice. |
| Grievance redressal, answered within 90 days | **To do** | Publish a grievance contact (name, email) in the app and notice; track requests in a shared inbox with dates. |

## Security safeguards (Rule 6)

| Requirement | Status | Where |
| --- | --- | --- |
| Encryption | **Done** | TLS 1.2+ at the load balancer (TLS 1.3 policy), TLS to RDS (`rds.force_ssl`) and Valkey (`rediss`). At rest: RDS and S3 encrypted; identity documents under their own KMS key; passwords Argon2id; refresh tokens, one-time codes and recovery codes stored only as hashes; TOTP secrets AES-GCM encrypted; full ID numbers never stored (last 4 + keyed fingerprint). |
| Access control | **Done** | Roles in signed tokens; admin routes need TOTP two-factor in production (`ADMIN_MFA_REQUIRED`); AWS access through IAM roles only, no stored keys (GitHub OIDC); database and cache reachable only from API tasks. |
| Visibility of access: logs and monitoring | **Done** | Append-only `platform.audit_log` (admin views of KYC and SOS, exports, decisions, role changes, two-factor, suspensions); CloudWatch alarms; WAF. |
| Keep logs and personal data of processing for at least a year | **Partly** | CloudWatch logs 400 days in production; audit log kept indefinitely; the retention job never deletes anything younger than a year. **Conflicts to decide with the lawyer:** identity-document images are purged 30 days after the decision and SOS locations after 90 days (data minimisation for very sensitive data). Rule 6 asks for one year "for detection of unauthorised access". The safest reading is to keep the purges and rely on the audit log and access logs, which are kept. |
| Backups and continuity | **Done** | RDS Multi-AZ, point-in-time recovery for 35 days, quarterly restore drill (`docs/runbooks/restore-drill.md`). |
| Contracts with processors (AWS, Razorpay, MSG91, Firebase, Anthropic, Voyage, the KYC vendor) | **To do** | Sign DPAs. Record each processor, the data it receives, and its region. AWS: ap-south-1 only. The assistant's model providers process chat text outside India: say so in the notice. The assistant's tools return no phone numbers or emails, and its output filter strips any that appear; what users type themselves still goes to the model. |

## Breach

| Requirement | Status | Where |
| --- | --- | --- |
| Intimation to the Board without delay and a detailed report within 72 hours; notice to each affected user | **Done (process)** | `docs/runbooks/breach-response.md`, with the CERT-In 6-hour report. Fill in the contacts table. |

## Retention schedule

| Data | Kept | Mechanism |
| --- | --- | --- |
| Account (anonymised on deletion) | while active | `DELETE /v1/me` |
| Profiles, availability, photo, emergency contacts, wishlist, cart | while active | erased on account deletion |
| One-time codes | 1 year after expiry | retention job (`privacy.Rules`, every 6 hours) |
| Sessions and two-factor sign-ins | 1 year after the sign-in ends | retention job |
| Notifications | 1 year | retention job |
| Event outbox | 1 year after publishing | retention job |
| Assistant chats | 1 year after the last message | retention job, and on account deletion |
| Partner offer clicks (who opened which hotel, rental or ride offer) | 400 days; the user link is cleared on account deletion | retention job |
| Recommendation model | replaced nightly; holds item pairs and counts only, no user data | recommender |
| Identity-document images | 30 days after the decision | `admin purge-kyc`, daily at 03:00 IST |
| Verification case records (verdicts, last 4, fingerprint) | indefinitely | needed to stop banned people re-registering. **Lawyer to confirm the period.** |
| SOS locations | 90 days (escalated incidents: kept) | SOS worker, hourly |
| Bookings, payments, refunds, payouts, ledger | 8 years | tax records. **Lawyer and CA to confirm.** Not deleted by code. |
| Chat messages, reviews | indefinitely (author shown as "Deleted user" after deletion) | **Decide a period** (for example 3 years after the trip). |
| Consent records, audit log | indefinitely | legal record |
| Application logs (CloudWatch) | 400 days | Terraform `log_retention_days` |
| Database backups | 35 days | RDS |

## Significant Data Fiduciary

Not expected at launch (it depends on volume and sensitivity as notified by the government). If notified: a Data Protection Officer in India, yearly DPIA and audit.

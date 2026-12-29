# Payments runbook

How money moves is in the README ("Payments, earnings and reviews at a glance"). This page is for when something looks wrong. Money mistakes are fixed by **new entries**, never by editing: the ledger rejects updates and deletes.

## Daily reconciliation

Every night the previous day's payments are checked against Razorpay. The `travelbuddy-production-reconciliation-mismatch` alarm fires when a run finds a difference.

```
GET /v1/admin/reconciliation              # recent runs
POST /v1/admin/reconciliation {"date": "2026-12-09"}   # re-run one day
```

A mismatch has `bookingId`, `ref` (Razorpay payment or transfer ID), `kind`, and the two amounts in paise: `ours` (the ledger) and `theirs` (Razorpay).

| `kind` | Meaning | What to do |
| --- | --- | --- |
| `missing_at_gateway` | We recorded a payment Razorpay doesn't know | Look the `ref` up in the Razorpay dashboard. If it really doesn't exist, this is a bug or tampering: **SEV1**, stop and investigate. |
| `amount` | Captured amount differs | Compare in the dashboard. Usually a partial capture; open the booking (`GET /v1/bookings/{bookingId}` as an admin) and its ledger entries (`payment.journal` where `booking_id` matches). |
| `refunded` | Refund totals differ | A refund is in flight (re-run tomorrow) or was made in the Razorpay dashboard by hand. Never refund from the dashboard: use the admin dispute endpoint so the ledger knows. |
| `fee` | Razorpay's fee differs from the ledger's fee entry | Usually GST on fees changed; re-run. If it persists, raise it with Razorpay. |
| `transfer_missing_at_gateway`, `transfer_amount`, `transfer_reversed` | The buddy's Route transfer disagrees | Check Route → Transfers in the dashboard. A failed transfer is retried by the worker; a reversal made by hand needs a correcting entry (ask engineering). |
| `gateway_balance` | For one trip, money in minus money out at the gateway doesn't match the ledger | Read every journal entry of the booking, compare with the dashboard's payment, refunds and transfers. |

Re-run the day after fixing. A run with `status: ok` closes it.

## A traveller paid but the trip isn't confirmed

1. Find the booking (`GET /v1/admin/bookings?status=...`, or by reference in the database). The payment is recorded by the webhook or the app's verify call, whichever arrives first. If neither arrived, nothing in our system asks Razorpay for it later: check the webhook's delivery attempts in the Razorpay dashboard (Razorpay retries failed deliveries for a while) and fix the cause, usually the webhook secret below.
2. Check the logs for `request_id`s around the payment, and Razorpay → Webhooks → delivery attempts. A signature failure means `RAZORPAY_WEBHOOK_SECRET` doesn't match the dashboard.
3. If the trip had already expired or closed, the payment is refunded in full automatically. Tell the traveller it takes 5–7 working days to reach them.

## Disputes ("report a problem")

Resolve with `POST /v1/admin/bookings/{id}/resolve {"refundAmountMinor": <paise>, "note": "..."}`. The refund comes out of the buddy's share and the commission in proportion. The buddy's held share is never released while a report is open, so decide within 72 hours where you can.

## Buddy payouts

- A buddy's share is held at Razorpay until 72 hours after the trip, then released. Razorpay settles it to their bank on its schedule (usually T+2 working days).
- Payout account changes go through support only (a fraud safeguard). Verify the buddy by a call to their verified phone number before changing anything.

## Alarms

| Alarm | First look |
| --- | --- |
| Reconciliation mismatch | This page, "Daily reconciliation" |
| Outbox failures | Logs for `outbox`; usually push or SMS vendors, not money |
| `PaymentStepFailed` rising (dashboard) | Logs with `table` = transfers or refunds; Razorpay status page; Route enabled and account active? |

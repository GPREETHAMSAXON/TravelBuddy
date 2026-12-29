// Package payment owns Razorpay orders, webhooks, the double-entry ledger, refunds and payouts. Phase 6.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package payment

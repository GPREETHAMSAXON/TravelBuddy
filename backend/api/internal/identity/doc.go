// Package identity owns accounts, sign-in (email, phone OTP, Google), sessions, devices and consent records. Phase 1.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package identity

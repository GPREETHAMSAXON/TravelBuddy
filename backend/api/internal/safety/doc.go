// Package safety owns SOS incidents, live location sharing and emergency alerts. Phase 7.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package safety

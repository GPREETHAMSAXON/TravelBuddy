// Package assistant proxies the Python AI service and exposes the tools it may call. Phase 8.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package assistant

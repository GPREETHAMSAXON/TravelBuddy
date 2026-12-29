// Package review owns reviews and rating aggregates. Phase 6.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package review

// Package availability owns buddy weekly slots and date exceptions, and answers "is this buddy free?". Phase 2.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package availability

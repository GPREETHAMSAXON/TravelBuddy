// Package messaging owns booking conversations and real-time delivery over WebSockets. Phase 5.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package messaging

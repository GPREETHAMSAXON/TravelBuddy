// Package notification owns push, SMS and email delivery and the in-app notification inbox. Phases 1 and 5.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package notification

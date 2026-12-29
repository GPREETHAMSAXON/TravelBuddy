// Package profile owns traveller and buddy profiles, preferences, languages, interests and emergency contacts. Phase 2.
//
// Each module keeps its own handlers, service and repository, stores its
// tables in its own Postgres schema, and talks to other modules only through
// their exported Go interfaces.
package profile

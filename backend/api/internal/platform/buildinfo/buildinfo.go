// Package buildinfo holds version metadata injected at build time with
//
//	-ldflags "-X travelbuddy/api/internal/platform/buildinfo.Version=1.2.3 -X travelbuddy/api/internal/platform/buildinfo.Commit=abc123"
package buildinfo

var (
	// Version is the semantic version of this build.
	Version = "dev"
	// Commit is the git commit SHA of this build.
	Commit = "unknown"
)

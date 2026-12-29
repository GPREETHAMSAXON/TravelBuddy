// Package migrations embeds the versioned SQL migrations so the migrate
// binary carries them and needs no files at runtime.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS

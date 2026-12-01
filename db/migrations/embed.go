// Package migrations embeds the goose SQL migrations so nothing is read from
// disk at runtime (Vercel's filesystem is read-only).
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS

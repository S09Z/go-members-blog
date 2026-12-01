// Package content embeds the Markdown posts so nothing is read from disk at
// runtime (Vercel's filesystem is read-only).
package content

import "embed"

// Posts holds every posts/*.md file.
//
//go:embed posts/*.md
var Posts embed.FS

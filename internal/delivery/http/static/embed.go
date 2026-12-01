// Package static embeds the CSS and JavaScript the site serves.
package static

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sync"
)

//go:embed app.css htmx.min.js
var files embed.FS

// FS returns the embedded assets (served under /static/).
func FS() fs.FS { return files }

var versions = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, name := range []string{"app.css", "htmx.min.js"} {
		b, err := files.ReadFile(name)
		if err != nil {
			panic("static: missing embedded asset " + name) // build-time bug, caught by tests
		}
		sum := sha256.Sum256(b)
		m[name] = hex.EncodeToString(sum[:])[:12]
	}
	return m
})

// URL returns the public URL for an embedded asset with a content hash in the
// query string, so the long-lived immutable cache never serves a stale file
// after a deploy.
func URL(name string) string {
	return "/static/" + name + "?v=" + versions()[name]
}

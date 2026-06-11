// Package web embeds the built dashboard SPA (web/dist) into the
// binary. A committed placeholder index.html keeps `go build` working
// without Node: a binary shipped before `make web-build` serves a page
// that says exactly how to fix it instead of failing opaquely.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the SPA filesystem rooted at dist/ (index.html at the
// FS root).
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// Unreachable: the embed directive guarantees dist/ exists at
		// compile time.
		panic("web: embedded dist missing: " + err.Error())
	}
	return sub
}

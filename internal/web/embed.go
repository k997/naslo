// Package web embeds the built SPA (web/ source, `npm run build` output)
// so nasd serves the Web Desktop from the same process as the product
// API — architecture.md §11.1/§12: one origin, one API surface, no
// separate web server deployment.
//
// The embed target is ./dist, kept in lockstep with web/vite.config.ts
// (`build.outDir: "../internal/web/dist"`). A minimal committed skeleton
// lives in dist so `go build ./...` never depends on the Node toolchain;
// `npm run build` regenerates it. See web/README.md.
package web

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Dist returns the embedded build output rooted at the dist directory
// (ready to hand to http.FS). A missing dist/index.html is a packaging
// bug, reported at access time rather than silently serving an empty site.
func Dist() (fs.FS, error) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil, fmt.Errorf("web: embed root dist missing: %w", err)
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, fmt.Errorf("web: embedded dist has no index.html (run `npm run build` in web/): %w", err)
	}
	return sub, nil
}

// Package webui serves the embedded single-page web UI.
//
// The files under dist/ are produced by `make web` (Vite builds web/ into
// ../internal/webui/dist) and are not committed; only dist/.gitkeep is, so
// the embed always compiles. When dist/index.html is missing (backend built
// without a frontend) a small placeholder page is served instead.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

//go:embed placeholder.html
var placeholder []byte

// FS returns the embedded dist directory.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist/ always exists (dist/.gitkeep is committed)
	}
	return sub
}

// Handler serves the UI: real files from dist/, /assets/* with immutable
// caching, and index.html (no-cache) for every other path (SPA fallback).
func Handler() http.Handler {
	return handler(FS())
}

func handler(files fs.FS) http.Handler {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		index = placeholder
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		name := strings.TrimPrefix(p, "/")

		if name != "" && name != "index.html" && name != ".gitkeep" {
			if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, files, name)
				return
			}
		}
		// SPA fallback.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Write(index)
	})
}

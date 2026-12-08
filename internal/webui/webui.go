// Package webui embeds the built React frontend (web/dist is copied into
// dist/ by `make build`) so Phoenix ships as a single binary.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var files embed.FS

// Handler serves the single page app. Unknown paths fall back to index.html
// so client-side routes work on reload.
func Handler() http.Handler {
	dist, _ := fs.Sub(files, "dist")
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("The Phoenix frontend has not been built. Run `make build`, or use `npm run dev` in web/ during development.\n"))
		})
	}
	fileServer := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(dist, name); err != nil {
			// Client-side route: hand it to the SPA.
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}
		if strings.HasPrefix(name, "assets/") {
			// Vite fingerprints asset names, so they can be cached forever.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fileServer.ServeHTTP(w, r)
	})
}

// IsFile reports whether path names a file of the built frontend (assets,
// favicon...), which are served without a session.
func IsFile(p string) bool {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		return false
	}
	name := strings.TrimPrefix(path.Clean(p), "/")
	if name == "" || name == "index.html" {
		return false
	}
	st, err := fs.Stat(dist, name)
	return err == nil && !st.IsDir()
}

package api

import (
	"io/fs"
	"net/http"
	"strings"
)

// spaHandler serves the embedded dashboard build: exact file hits go
// to the file server (hashed /assets/* get immutable caching), every
// other path falls back to index.html so client-side routes survive a
// deep-link refresh. /api/* never reaches here — the mux routes it to
// the JSON handlers (specific patterns win).
func (s *Server) spaHandler() http.HandlerFunc {
	dist := s.deps.SPA
	if dist == nil {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			http.Error(w, "xui-seller API is running; the dashboard SPA is not embedded in this build (run `make web-build`, then rebuild)", http.StatusNotFound)
		}
	}
	fileServer := http.FileServerFS(dist)
	return func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" && p != "index.html" {
			if st, err := fs.Stat(dist, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite content-hashes asset filenames — cache forever.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "index.html missing from embedded SPA", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(index)
	}
}

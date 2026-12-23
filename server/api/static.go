package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// staticHandler serves the built SvelteKit web client from dir as a
// single-page application. Unknown API/KNP/discovery routes return a JSON 404
// instead of the SPA shell; known non-file paths fall back to index.html.
func staticHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") ||
			strings.HasPrefix(r.URL.Path, "/knp/") ||
			strings.HasPrefix(r.URL.Path, "/.well-known/") ||
			r.URL.Path == "/healthz" {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: errorDetail{Code: "not_found", Message: "route not found"}})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: errorDetail{Code: "not_found", Message: "route not found"}})
			return
		}
		clean := filepath.Clean("/" + r.URL.Path)
		target := filepath.Join(dir, filepath.FromSlash(clean))
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			switch strings.ToLower(filepath.Ext(clean)) {
			case ".webmanifest":
				w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
			case ".js":
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			if filepath.ToSlash(clean) == "/sw.js" {
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				w.Header().Set("Service-Worker-Allowed", "/")
			}
			files.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, index)
	})
}

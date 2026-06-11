package api

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPA_ServeAndFallback(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.deps.SPA = fstest.MapFS{
		"index.html":        {Data: []byte("<html>SPA SHELL</html>")},
		"assets/app-abc.js": {Data: []byte("console.log('hi')")},
	}
	// Re-register routes against the patched FS: spaHandler captured
	// deps.SPA at routes() time inside New, so rebuild the server.
	srv = New(srv.deps)

	// Exact asset hit → file bytes + immutable cache.
	rec := do(t, srv, http.MethodGet, "/assets/app-abc.js", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset: %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("asset cache-control = %q", cc)
	}

	// Root and deep client routes → index.html with no-store.
	for _, path := range []string{"/", "/orders", "/settings/networks"} {
		rec := do(t, srv, http.MethodGet, path, "", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SPA SHELL") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s cache-control = %q", path, cc)
		}
	}

	// API misses stay JSON 404 — never the SPA shell.
	rec = do(t, srv, http.MethodGet, "/api/definitely-not-a-route", "", "")
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "SPA SHELL") {
		t.Errorf("api 404 leaked the SPA: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSPA_NilFSFallsBackToHint(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.deps.SPA = nil
	srv = New(srv.deps)

	rec := do(t, srv, http.MethodGet, "/", "", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "make web-build") {
		t.Errorf("nil SPA hint: %d %s", rec.Code, rec.Body.String())
	}
}

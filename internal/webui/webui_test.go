package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(h http.Handler, p string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
	return rec
}

func TestPlaceholderWhenNoBuild(t *testing.T) {
	h := handler(fstest.MapFS{".gitkeep": &fstest.MapFile{}})
	for _, p := range []string{"/", "/index.html", "/some/deep/route", "/.gitkeep"} {
		rec := get(h, p)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Foldstow backend is running") {
			t.Errorf("%s: code=%d body=%.60q", p, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control=%q", p, cc)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type=%q", p, ct)
		}
	}
}

func TestBuiltUI(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":          &fstest.MapFile{Data: []byte("<html>real ui</html>")},
		"favicon.svg":         &fstest.MapFile{Data: []byte("<svg/>")},
		"assets/app-abc12.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	})
	for _, p := range []string{"/", "/index.html", "/files/demo/Documents"} {
		rec := get(h, p)
		if rec.Code != 200 || rec.Body.String() != "<html>real ui</html>" {
			t.Errorf("%s: code=%d body=%q", p, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: index must be no-cache", p)
		}
	}
	rec := get(h, "/assets/app-abc12.js")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("asset: code=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("asset Content-Type=%q", ct)
	}
	rec = get(h, "/favicon.svg")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(rec.Header().Get("Content-Type"), "svg") {
		t.Errorf("favicon: code=%d cc=%q ct=%q", rec.Code, rec.Header().Get("Cache-Control"), rec.Header().Get("Content-Type"))
	}
	// Unknown asset path falls back to index (SPA), a POST is rejected.
	if rec := get(h, "/assets/missing.js"); rec.Body.String() != "<html>real ui</html>" {
		t.Error("missing asset should fall back to index")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: code=%d", rec.Code)
	}
}

func TestEmbeddedHandlerServes(t *testing.T) {
	// Whatever is in dist/ right now (placeholder or a real build), the root
	// must serve HTML.
	rec := get(Handler(), "/")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestContentSecurityPolicyHashesInlineScripts(t *testing.T) {
	files := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(
		`<html><head><script>document.documentElement.classList.add("dark")</script>` +
			`<script type="module" crossorigin src="/assets/app.js"></script></head></html>`)}}
	csp := contentSecurityPolicy(files)
	// sha256 of the inline script body, base64.
	const want = "'sha256-"
	if !strings.Contains(csp, "script-src 'self' "+want) || strings.Count(csp, want) != 1 {
		t.Errorf("CSP should hash exactly the one inline script: %s", csp)
	}
	for _, d := range []string{"frame-ancestors 'none'", "object-src 'none'", "default-src 'self'", "img-src 'self' data: blob:"} {
		if !strings.Contains(csp, d) {
			t.Errorf("CSP missing %q: %s", d, csp)
		}
	}
	if strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Errorf("inline scripts must not be allowed wholesale: %s", csp)
	}
}

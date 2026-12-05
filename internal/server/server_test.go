package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daprior/foldstow/internal/config"
)

func TestNewHandlerMountsAPIAndUI(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
	cfg := config.Default()
	cfg.Server.DataDir = filepath.Join(dir, "data")
	cfg.Sources = []config.Source{{Name: "My Files", Path: dir}, {Name: "my files", Path: dir, ReadOnly: true}}
	srcs, err := BuildSources(cfg.Sources)
	if err != nil {
		t.Fatal(err)
	}
	if srcs[0].ID != "my-files" || srcs[1].ID != "my-files-2" {
		t.Errorf("ids = %s, %s", srcs[0].ID, srcs[1].ID)
	}
	cfg.Auth.Mode = config.AuthNone
	app, err := NewApp(context.Background(), cfg, srcs, "t", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := app.Handler
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return rec
	}
	if rec := get("/api/health"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Errorf("health: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/api/fs/my-files/a.txt"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hasPreview":false`) {
		t.Errorf("fs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/anything/else"); rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("ui fallback: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Security headers on the SPA and the API.
	for _, p := range []string{"/", "/files/x", "/api/health"} {
		hdr := get(p).Header()
		if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Referrer-Policy") != "same-origin" || hdr.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: missing security headers: %v", p, hdr)
		}
		csp := hdr.Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP = %q", p, csp)
		}
		if strings.HasPrefix(p, "/api/") != strings.Contains(csp, "sandbox") {
			t.Errorf("%s: API responses (only) should be sandboxed: %q", p, csp)
		}
	}

	// With a baseURL everything moves under the prefix.
	cfg.Server.BaseURL = "/foldstow"
	app2, _ := NewApp(context.Background(), cfg, srcs, "t", slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer app2.Close()
	h = app2.Handler
	if rec := get("/foldstow/api/health"); rec.Code != 200 {
		t.Errorf("prefixed health: %d", rec.Code)
	}
	if rec := get("/api/health"); rec.Code != 404 {
		t.Errorf("unprefixed should be 404, got %d", rec.Code)
	}
	if rec := get("/foldstow"); rec.Code != 301 || rec.Header().Get("Location") != "/foldstow/" {
		t.Errorf("bare prefix should redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestNewAppLocalAuthBootstrap(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Server.DataDir = filepath.Join(dir, "data")
	cfg.Auth.Admin = config.AdminBoot{Username: "Admin", Password: "admin1234"}
	cfg.Sources = []config.Source{{Name: "Files", Path: dir}}
	srcs, _ := BuildSources(cfg.Sources)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := NewApp(context.Background(), cfg, srcs, "t", log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(DBPath(cfg.Server.DataDir)); err != nil {
		t.Error("foldstow.db not created")
	}
	rec := httptest.NewRecorder()
	app.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sources", nil))
	if rec.Code != 401 {
		t.Errorf("unauthenticated /api/sources = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	app.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"setupRequired":false`) || !strings.Contains(rec.Body.String(), `"authenticated":false`) {
		t.Errorf("status = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	login := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"admin1234"}`))
	login.Header.Set("X-Foldstow-Client", "web")
	app.Handler.ServeHTTP(rec, login)
	if rec.Code != 200 || len(rec.Result().Cookies()) != 1 {
		t.Errorf("bootstrapped admin login = %d %s", rec.Code, rec.Body.String())
	}
	app.Close()
	// Reopen: admin persists, bootstrap does not duplicate.
	app, err = NewApp(context.Background(), cfg, srcs, "t", log)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if n, _ := app.Auth.Store.CountUsers(context.Background()); n != 1 {
		t.Errorf("users after reopen = %d", n)
	}
}

func TestBuildSourcesMissingDir(t *testing.T) {
	if _, err := BuildSources([]config.Source{{Name: "X", Path: filepath.Join(t.TempDir(), "nope")}}); err == nil {
		t.Error("expected error for missing directory")
	}
}

func TestURLs(t *testing.T) {
	if got := urls("127.0.0.1", 8080, ""); len(got) != 1 || got[0] != "http://127.0.0.1:8080" {
		t.Errorf("urls = %v", got)
	}
	if got := urls("::1", 9000, "/foldstow"); got[0] != "http://[::1]:9000/foldstow" {
		t.Errorf("urls = %v", got)
	}
	if got := urls("0.0.0.0", 8080, ""); got[0] != "http://localhost:8080" {
		t.Errorf("urls = %v", got)
	}
}

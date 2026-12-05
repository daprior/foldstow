package api

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// User files served by /api/raw must never run script in the app origin.
func TestRawUserContentIsSandboxed(t *testing.T) {
	e := newEnv(t)
	files := map[string]string{
		"evil.html": "<script>alert(1)</script>",
		"evil.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"evil.xml":  `<?xml version="1.0"?><x/>`,
		"doc.pdf":   "%PDF-1.4\n",
		"noext":     "<html><script>alert(1)</script></html>", // sniffed as text/html
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(e.root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name        string
		disposition string // prefix
		sandbox     bool
	}{
		{"evil.html", "attachment", true},
		{"noext", "attachment", true},
		{"evil.xml", "attachment", true},
		{"evil.svg", "inline", true},
		{"hello.txt", "inline", true},
		{"pic.png", "inline", true},
		{"doc.pdf", "inline", false},
	}
	for _, c := range cases {
		rec := e.do("GET", "/api/raw/demo/"+c.name+"?inline=1", nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", c.name, rec.Code)
		}
		hdr := rec.Header()
		if cd := hdr.Get("Content-Disposition"); !strings.HasPrefix(cd, c.disposition+";") {
			t.Errorf("%s: Content-Disposition = %q, want %s", c.name, cd, c.disposition)
		}
		csp := hdr.Get("Content-Security-Policy")
		if c.sandbox != strings.Contains(csp, "sandbox") {
			t.Errorf("%s: CSP = %q, sandbox want %v", c.name, csp, c.sandbox)
		}
		if c.sandbox && !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: CSP = %q, want default-src 'none'", c.name, csp)
		}
		if !strings.Contains(csp, "frame-ancestors 'self'") {
			t.Errorf("%s: CSP = %q, want frame-ancestors 'self'", c.name, csp)
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("X-Frame-Options") != "SAMEORIGIN" {
			t.Errorf("%s: nosniff/XFO = %q/%q", c.name, hdr.Get("X-Content-Type-Options"), hdr.Get("X-Frame-Options"))
		}
	}
}

// A file symlink inside a folder must not pull a file from outside the
// source into a zip download.
func TestZipSkipsSymlinksLeavingTheSource(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("root:x:0:0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "passwd"), filepath.Join(e.root, "Documents", "leak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.root, "hello.txt"), filepath.Join(e.root, "Documents", "ok-link")); err != nil {
		t.Fatal(err)
	}
	rec := e.do("GET", "/api/raw/demo/Documents", nil)
	if rec.Code != 200 {
		t.Fatalf("zip: %d", rec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if names["Documents/leak"] {
		t.Error("zip contains a symlink target outside the source")
	}
	if !names["Documents/ok-link"] {
		t.Errorf("zip should keep symlinks that stay inside the source: %v", names)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("root:x:0:0")) {
		t.Error("outside file content leaked into the zip")
	}

	// Listing and search do not reveal the escaping link either.
	if body := e.do("GET", "/api/fs/demo/Documents", nil).Body.String(); strings.Contains(body, `"leak"`) {
		t.Errorf("listing shows escaping symlink: %s", body)
	}
	if body := e.do("GET", "/api/search?source=demo&q=leak", nil).Body.String(); strings.Contains(body, `"leak"`) {
		t.Errorf("search shows escaping symlink: %s", body)
	}
}

// Login and setup are public POSTs; without the CSRF header a cross-site
// text/plain form could submit them.
func TestPublicPostsNeedCSRFHeader(t *testing.T) {
	e := newAuthEnv(t)
	c := &client{env: e}
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 403, "csrf")
	c.csrf = true
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")
	c.csrf = false
	c.expect(c.do("POST", "/api/auth/login", `{"username":"admin","password":"admin1234"}`), 403, "csrf")
	c.csrf = true
	c.expect(c.login("admin", "admin1234"), 200, "")
}

package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/preview"
	"github.com/daprior/foldstow/internal/source"
)

type env struct {
	t       *testing.T
	h       http.Handler
	root    string
	roRoot  string
	dataDir string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "demo")
	ro := filepath.Join(base, "ro")
	data := filepath.Join(base, "data")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "Documents", "sub"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "Empty"), 0o755))
	must(os.MkdirAll(ro, 0o755))
	must(os.WriteFile(filepath.Join(root, "Documents", "notes.md"), []byte("# Notes\nhello\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "Documents", "sub", "deep.txt"), []byte("deep"), 0o644))
	must(os.WriteFile(filepath.Join(root, "Documents", "Ø-tur 2026.md"), []byte("tur"), 0o644))
	must(os.WriteFile(filepath.Join(root, "hello.txt"), []byte("0123456789"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".secret.txt"), []byte("s"), 0o644))
	must(os.WriteFile(filepath.Join(ro, "r.txt"), []byte("r"), 0o644))

	// A generated PNG for previews.
	img := image.NewRGBA(image.Rect(0, 0, 300, 150))
	for y := 0; y < 150; y++ {
		for x := 0; x < 300; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y * 2), 200, 255})
		}
	}
	var buf bytes.Buffer
	must(png.Encode(&buf, img))
	must(os.WriteFile(filepath.Join(root, "pic.png"), buf.Bytes(), 0o644))

	s1, err := source.New("demo", "Demo", root, false)
	must(err)
	s1.HasPreview = preview.Supported
	s2, err := source.New("ro", "Read Only", ro, true)
	must(err)
	gen, err := preview.New(data)
	must(err)
	h := New(Deps{
		Sources: []*source.Source{s1, s2},
		Preview: gen,
		Version: "test",
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return &env{t: t, h: h, root: s1.Root, roRoot: s2.Root, dataDir: data}
}

func (e *env) do(method, target string, body io.Reader, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	// The web UI always sends the CSRF header; auth.mode none requires it.
	req.Header.Set(auth.ClientHeader, auth.ClientValue)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) json(rec *httptest.ResponseRecorder) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		e.t.Fatalf("bad json (%d): %s", rec.Code, rec.Body.String())
	}
	return m
}

func (e *env) expectError(rec *httptest.ResponseRecorder, status int, code string) {
	e.t.Helper()
	if rec.Code != status {
		e.t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	m := e.json(rec)
	errObj, _ := m["error"].(map[string]any)
	if errObj["code"] != code {
		e.t.Errorf("error code = %v, want %s (body=%s)", errObj["code"], code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		e.t.Errorf("JSON responses must be no-store")
	}
}

func TestHealthAndSources(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/health", nil)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	m := e.json(rec)
	if m["status"] != "ok" || m["version"] != "test" {
		t.Errorf("health = %v", m)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("missing no-store")
	}

	rec = e.do("GET", "/api/sources", nil)
	m = e.json(rec)
	srcs := m["sources"].([]any)
	if len(srcs) != 2 {
		t.Fatalf("sources = %v", srcs)
	}
	first := srcs[0].(map[string]any)
	if first["id"] != "demo" || first["name"] != "Demo" || first["readOnly"] != false {
		t.Errorf("source[0] = %v", first)
	}
	if second := srcs[1].(map[string]any); second["readOnly"] != true {
		t.Errorf("source[1] = %v", second)
	}

	rec = e.do("GET", "/api/usage/demo", nil)
	m = e.json(rec)
	if m["total"].(float64) <= 0 {
		t.Errorf("usage = %v", m)
	}
	e.expectError(e.do("GET", "/api/usage/nope", nil), 404, "unknown_source")
	e.expectError(e.do("GET", "/api/nothing", nil), 404, "not_found")
}

func TestList(t *testing.T) {
	e := newEnv(t)
	for _, target := range []string{"/api/fs/demo", "/api/fs/demo/"} {
		rec := e.do("GET", target, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body.String())
		}
		m := e.json(rec)
		if m["isDir"] != true || m["path"] != "" || m["name"] != "Demo" || m["mime"] != "inode/directory" {
			t.Errorf("root listing: %v", m)
		}
		items := m["items"].([]any)
		names := map[string]map[string]any{}
		for _, it := range items {
			im := it.(map[string]any)
			names[im["name"].(string)] = im
		}
		if len(names) != 5 {
			t.Errorf("expected 5 items, got %d: %v", len(names), names)
		}
		if names[".secret.txt"]["isHidden"] != true {
			t.Error("hidden flag missing")
		}
		if names["hello.txt"]["isHidden"] != false || names["hello.txt"]["ext"] != "txt" || names["hello.txt"]["mime"] != "text/plain" || names["hello.txt"]["size"].(float64) != 10 {
			t.Errorf("hello.txt = %v", names["hello.txt"])
		}
		if names["pic.png"]["hasPreview"] != true {
			t.Error("png should have preview")
		}
		if names["Documents"]["itemCount"].(float64) != 3 {
			t.Errorf("Documents itemCount = %v", names["Documents"]["itemCount"])
		}
		if _, ok := names["Documents"]["ext"]; ok {
			t.Error("directories should not carry ext")
		}
		mod := names["hello.txt"]["modified"].(string)
		if !strings.Contains(mod, "T") || strings.Contains(mod, ".") {
			t.Errorf("modified should be RFC3339 without fraction: %q", mod)
		}
	}

	// Sub directory and encoded names.
	rec := e.do("GET", "/api/fs/demo/Documents", nil)
	m := e.json(rec)
	if m["path"] != "Documents" || m["name"] != "Documents" {
		t.Errorf("Documents: %v", m)
	}
	rec = e.do("GET", "/api/fs/demo/Documents/"+url.PathEscape("Ø-tur 2026.md"), nil)
	if rec.Code != 200 {
		t.Fatalf("unicode path: %d %s", rec.Code, rec.Body.String())
	}
	m = e.json(rec)
	if m["name"] != "Ø-tur 2026.md" || m["path"] != "Documents/Ø-tur 2026.md" || m["isDir"] != false {
		t.Errorf("unicode stat: %v", m)
	}
	if _, ok := m["items"]; ok {
		t.Error("file stat must not have items")
	}

	// Empty dir has items: [].
	rec = e.do("GET", "/api/fs/demo/Empty", nil)
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("empty dir should have items: [] -> %s", rec.Body.String())
	}

	e.expectError(e.do("GET", "/api/fs/demo/nope.txt", nil), 404, "not_found")
	e.expectError(e.do("GET", "/api/fs/nosuch/", nil), 404, "unknown_source")
	e.expectError(e.do("GET", "/api/fs/demo/../etc", nil), 400, "invalid_path")
	e.expectError(e.do("GET", "/api/fs/demo/%2e%2e/etc", nil), 400, "invalid_path")
	e.expectError(e.do("GET", "/api/fs/demo/a%00b", nil), 400, "invalid_path")
}

func TestMkdir(t *testing.T) {
	e := newEnv(t)
	rec := e.do("POST", "/api/fs/demo/New%20Folder/inner", strings.NewReader(`{"type":"dir"}`))
	if rec.Code != 201 {
		t.Fatalf("mkdir: %d %s", rec.Code, rec.Body.String())
	}
	m := e.json(rec)
	if m["isDir"] != true || m["path"] != "New Folder/inner" || m["name"] != "inner" {
		t.Errorf("mkdir response: %v", m)
	}
	if _, ok := m["items"]; !ok {
		t.Error("dir stat should include items")
	}
	e.expectError(e.do("POST", "/api/fs/demo/x", strings.NewReader(`{"type":"file"}`)), 400, "bad_request")
	e.expectError(e.do("POST", "/api/fs/demo/x", strings.NewReader(`garbage`)), 400, "bad_request")
	e.expectError(e.do("POST", "/api/fs/demo/hello.txt", strings.NewReader(`{"type":"dir"}`)), 409, "conflict")
	e.expectError(e.do("POST", "/api/fs/ro/x", strings.NewReader(`{"type":"dir"}`)), 403, "read_only")
	e.expectError(e.do("POST", "/api/fs/demo/", strings.NewReader(`{"type":"dir"}`)), 400, "invalid_name")
	e.expectError(e.do("POST", "/api/fs/demo/a%5Cb", strings.NewReader(`{"type":"dir"}`)), 400, "invalid_path") // backslash is rejected in every segment
}

func TestPut(t *testing.T) {
	e := newEnv(t)
	rec := e.do("PUT", "/api/fs/demo/Documents/upload.txt", strings.NewReader("uploaded"), "X-Modified", "2021-05-06T07:08:09Z")
	if rec.Code != 201 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	m := e.json(rec)
	if m["size"].(float64) != 8 || m["path"] != "Documents/upload.txt" || m["mime"] != "text/plain" {
		t.Errorf("put response: %v", m)
	}
	if !strings.HasPrefix(m["modified"].(string), "2021-05-06T") {
		t.Errorf("X-Modified not applied: %v", m["modified"])
	}
	b, _ := os.ReadFile(filepath.Join(e.root, "Documents", "upload.txt"))
	if string(b) != "uploaded" {
		t.Errorf("content = %q", b)
	}
	e.expectError(e.do("PUT", "/api/fs/demo/Documents/upload.txt", strings.NewReader("x")), 409, "conflict")
	rec = e.do("PUT", "/api/fs/demo/Documents/upload.txt?overwrite=true", strings.NewReader("new content"))
	if rec.Code != 200 {
		t.Fatalf("overwrite: %d %s", rec.Code, rec.Body.String())
	}
	if e.json(rec)["size"].(float64) != 11 {
		t.Error("overwrite size wrong")
	}
	e.expectError(e.do("PUT", "/api/fs/demo/x.txt", strings.NewReader("x"), "X-Modified", "yesterday"), 400, "bad_request")
	e.expectError(e.do("PUT", "/api/fs/demo/missing/x.txt", strings.NewReader("x")), 404, "not_found")
	e.expectError(e.do("PUT", "/api/fs/demo/Documents?overwrite=true", strings.NewReader("x")), 409, "conflict")
	e.expectError(e.do("PUT", "/api/fs/ro/x.txt", strings.NewReader("x")), 403, "read_only")
	e.expectError(e.do("PUT", "/api/fs/demo/", strings.NewReader("x")), 400, "invalid_name")
	e.expectError(e.do("PUT", "/api/fs/demo/..%2Fescape.txt", strings.NewReader("x")), 400, "invalid_path")

	// A large body streams through (1 MiB here, enough to exceed any buffer
	// a naive implementation would use) and lands intact.
	big := bytes.Repeat([]byte("abcdefgh"), 128*1024)
	rec = e.do("PUT", "/api/fs/demo/big.bin", bytes.NewReader(big))
	if rec.Code != 201 {
		t.Fatalf("big put: %d", rec.Code)
	}
	fi, _ := os.Stat(filepath.Join(e.root, "big.bin"))
	if fi.Size() != int64(len(big)) {
		t.Errorf("big size = %d", fi.Size())
	}
}

func TestMaxUpload(t *testing.T) {
	e := newEnv(t)
	s, _ := source.New("d", "D", e.root, false)
	h := New(Deps{Sources: []*source.Source{s}, MaxUpload: 10, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	req := httptest.NewRequest("PUT", "/api/fs/d/toobig.txt", strings.NewReader("this is more than ten bytes"))
	req.Header.Set(auth.ClientHeader, auth.ClientValue)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 413 || !strings.Contains(rec.Body.String(), "too_large") {
		t.Errorf("want 413 too_large, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(e.root, "toobig.txt")); err == nil {
		t.Error("partial file must not be left behind")
	}
}

func TestPatch(t *testing.T) {
	e := newEnv(t)
	patch := func(p, body string) *httptest.ResponseRecorder {
		return e.do("PATCH", p, strings.NewReader(body))
	}
	rec := patch("/api/fs/demo/hello.txt", `{"action":"rename","destination":"Documents/hi.txt"}`)
	if rec.Code != 200 {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body.String())
	}
	m := e.json(rec)
	if m["path"] != "Documents/hi.txt" || m["name"] != "hi.txt" {
		t.Errorf("rename response: %v", m)
	}
	if _, err := os.Stat(filepath.Join(e.root, "hello.txt")); !os.IsNotExist(err) {
		t.Error("source still exists")
	}
	e.expectError(patch("/api/fs/demo/Documents/hi.txt", `{"action":"move","destination":"Documents/notes.md"}`), 409, "conflict")
	rec = patch("/api/fs/demo/Documents/hi.txt", `{"action":"move","destination":"Documents/notes.md","overwrite":true}`)
	if rec.Code != 200 {
		t.Fatalf("overwrite move: %d %s", rec.Code, rec.Body.String())
	}
	b, _ := os.ReadFile(filepath.Join(e.root, "Documents", "notes.md"))
	if string(b) != "0123456789" {
		t.Errorf("overwritten content = %q", b)
	}

	rec = patch("/api/fs/demo/Documents", `{"action":"copy","destination":"Backup"}`)
	if rec.Code != 200 {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body.String())
	}
	m = e.json(rec)
	if m["isDir"] != true || m["path"] != "Backup" {
		t.Errorf("copy response: %v", m)
	}
	if _, err := os.Stat(filepath.Join(e.root, "Backup", "sub", "deep.txt")); err != nil {
		t.Error("recursive copy incomplete")
	}
	if _, err := os.Stat(filepath.Join(e.root, "Documents", "sub", "deep.txt")); err != nil {
		t.Error("copy removed the source")
	}

	e.expectError(patch("/api/fs/demo/Documents", `{"action":"move","destination":"Documents/sub/x"}`), 400, "bad_request")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"copy","destination":"Documents/x"}`), 400, "bad_request")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"explode","destination":"x"}`), 400, "bad_request")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"move"}`), 400, "bad_request")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"move","destination":"../out"}`), 400, "invalid_path")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"move","destination":"bad\\name"}`), 400, "invalid_name")
	e.expectError(patch("/api/fs/demo/nope", `{"action":"move","destination":"x"}`), 404, "not_found")
	e.expectError(patch("/api/fs/demo/Documents", `{"action":"move","destination":"missing/x"}`), 404, "not_found")
	e.expectError(patch("/api/fs/ro/r.txt", `{"action":"move","destination":"x"}`), 403, "read_only")
	e.expectError(patch("/api/fs/demo/", `{"action":"move","destination":"x"}`), 403, "forbidden")
}

func TestDelete(t *testing.T) {
	e := newEnv(t)
	rec := e.do("DELETE", "/api/fs/demo/Documents", nil)
	if rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(e.root, "Documents")); !os.IsNotExist(err) {
		t.Error("not deleted")
	}
	e.expectError(e.do("DELETE", "/api/fs/demo/Documents", nil), 404, "not_found")
	e.expectError(e.do("DELETE", "/api/fs/demo/", nil), 403, "forbidden")
	e.expectError(e.do("DELETE", "/api/fs/demo", nil), 403, "forbidden")
	e.expectError(e.do("DELETE", "/api/fs/demo/.", nil), 403, "forbidden")
	e.expectError(e.do("DELETE", "/api/fs/ro/r.txt", nil), 403, "read_only")
	e.expectError(e.do("DELETE", "/api/fs/demo/..", nil), 400, "invalid_path")
}

func TestRaw(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/raw/demo/hello.txt", nil)
	if rec.Code != 200 || rec.Body.String() != "0123456789" {
		t.Fatalf("raw: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Error("missing Accept-Ranges")
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `inline; filename="hello.txt"` {
		t.Errorf("Content-Disposition = %q", cd)
	}

	// Range request.
	rec = e.do("GET", "/api/raw/demo/hello.txt", nil, "Range", "bytes=2-5")
	if rec.Code != 206 || rec.Body.String() != "2345" {
		t.Errorf("range: %d %q", rec.Code, rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 2-5/10" {
		t.Errorf("Content-Range = %q", cr)
	}

	// Download + unicode filename.
	rec = e.do("GET", "/api/raw/demo/Documents/"+url.PathEscape("Ø-tur 2026.md")+"?dl=1", nil)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="_-tur 2026.md"; filename*=UTF-8''%C3%98-tur%202026.md`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
		t.Errorf("md Content-Type = %q", ct)
	}

	// HEAD works via GetHead.
	rec = e.do("HEAD", "/api/raw/demo/hello.txt", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Length") != "10" {
		t.Errorf("HEAD: %d %v", rec.Code, rec.Header())
	}

	e.expectError(e.do("GET", "/api/raw/demo/nope", nil), 404, "not_found")
	e.expectError(e.do("GET", "/api/raw/demo/../x", nil), 400, "invalid_path")
	e.expectError(e.do("GET", "/api/raw/zzz/x", nil), 404, "unknown_source")
}

func TestZip(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/raw/demo/Documents", nil)
	if rec.Code != 200 {
		t.Fatalf("zip: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/zip" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="Documents.zip"` {
		t.Errorf("Content-Disposition = %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			got[f.Name] = "<dir>"
			continue
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	want := map[string]string{
		"Documents/notes.md":      "# Notes\nhello\n",
		"Documents/sub/":          "<dir>",
		"Documents/sub/deep.txt":  "deep",
		"Documents/Ø-tur 2026.md": "tur",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("zip entry %q = %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("zip entries = %v", got)
	}

	// Root zip is named after the source; inline=1 flips disposition.
	rec = e.do("GET", "/api/raw/demo?inline=1", nil)
	if cd := rec.Header().Get("Content-Disposition"); cd != `inline; filename="Demo.zip"` {
		t.Errorf("root zip disposition = %q", cd)
	}
	if _, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err != nil {
		t.Errorf("root zip unreadable: %v", err)
	}
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/search?source=demo&q=NOTES", nil)
	if rec.Code != 200 {
		t.Fatalf("search: %d %s", rec.Code, rec.Body.String())
	}
	m := e.json(rec)
	items := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["path"] != "Documents/notes.md" || m["truncated"] != false {
		t.Errorf("search result: %v", m)
	}
	rec = e.do("GET", "/api/search?source=demo&q=.&limit=2", nil)
	m = e.json(rec)
	if len(m["items"].([]any)) != 2 || m["truncated"] != true {
		t.Errorf("limit: %v", m)
	}
	rec = e.do("GET", "/api/search?source=demo&q=deep&path=Documents/sub", nil)
	if len(e.json(rec)["items"].([]any)) != 1 {
		t.Error("scoped search failed")
	}
	rec = e.do("GET", "/api/search?source=demo&q=secret", nil)
	if len(e.json(rec)["items"].([]any)) != 0 {
		t.Error("hidden file should be skipped without hidden=1")
	}
	rec = e.do("GET", "/api/search?source=demo&q=secret&hidden=1", nil)
	if len(e.json(rec)["items"].([]any)) != 1 {
		t.Error("hidden=1 should include hidden files")
	}
	e.expectError(e.do("GET", "/api/search?q=x", nil), 400, "bad_request")
	e.expectError(e.do("GET", "/api/search?source=demo", nil), 400, "bad_request")
	e.expectError(e.do("GET", "/api/search?source=demo&q=x&limit=abc", nil), 400, "bad_request")
	e.expectError(e.do("GET", "/api/search?source=nope&q=x", nil), 404, "unknown_source")
	e.expectError(e.do("GET", "/api/search?source=demo&q=x&path=../x", nil), 400, "invalid_path")
	e.expectError(e.do("GET", "/api/search?source=demo&q=x&path=hello.txt", nil), 404, "not_found")
}

func TestPreview(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/preview/demo/pic.png?size=128", nil)
	if rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=31536000" {
		t.Errorf("Cache-Control = %q", cc)
	}
	img, err := jpeg.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
		t.Errorf("thumb bounds = %v", img.Bounds())
	}
	// Default size is 256.
	rec = e.do("GET", "/api/preview/demo/pic.png", nil)
	img, _ = jpeg.Decode(bytes.NewReader(rec.Body.Bytes()))
	if img == nil || img.Bounds().Dx() != 256 {
		t.Errorf("default size thumb = %v", img)
	}
	// Cache file exists.
	entries, _ := os.ReadDir(filepath.Join(e.dataDir, "cache", "thumbs"))
	if len(entries) != 2 {
		t.Errorf("expected 2 cached thumbnails, got %d", len(entries))
	}

	e.expectError(e.do("GET", "/api/preview/demo/hello.txt", nil), 415, "unsupported")
	e.expectError(e.do("GET", "/api/preview/demo/Documents", nil), 415, "unsupported")
	e.expectError(e.do("GET", "/api/preview/demo/pic.png?size=300", nil), 400, "bad_request")
	e.expectError(e.do("GET", "/api/preview/demo/nope.png", nil), 404, "not_found")
}

func TestContentDisposition(t *testing.T) {
	cases := map[string]string{
		"plain.txt":      `inline; filename="plain.txt"`,
		`qu"ote.txt`:     `inline; filename="qu_ote.txt"`,
		"Ø-tur 2026.md":  `inline; filename="_-tur 2026.md"; filename*=UTF-8''%C3%98-tur%202026.md`,
		"Holiday photos": `inline; filename="Holiday photos"`,
	}
	for in, want := range cases {
		if got := contentDisposition("inline", in); got != want {
			t.Errorf("contentDisposition(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPanicRecovery(t *testing.T) {
	e := newEnv(t)
	s, _ := source.New("boom", "Boom", e.root, false)
	s.HasPreview = func(string) bool { panic("boom") }
	h := New(Deps{Sources: []*source.Source{s}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/fs/boom/", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"internal"`) {
		t.Errorf("panic should give 500 internal, got %d %s", rec.Code, rec.Body.String())
	}
}

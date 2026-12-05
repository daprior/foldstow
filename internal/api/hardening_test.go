package api

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Regression tests for the pre-release security review (C1–C8, S1–S8).
// Each test reproduces the original exploit and asserts it now fails.

func bobSecret(e *authEnv) string {
	b, _ := os.ReadFile(filepath.Join(e.root, "Users", "bob", "bob.txt"))
	return string(b)
}

// C1a: a scoped member replaces the parent of an in-progress upload with a
// relative symlink into another user's folder before the final chunk.
func TestC1UploadFinalizeCannotFollowPlantedSymlink(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)

	_, id := createUpload(anna, `{"sourceId":"demo","path":"sub/lnk/bob.txt","size":5,"overwrite":true}`)
	lnk := filepath.Join(e.root, "Users", "anna", "sub", "lnk")
	if fi, err := os.Stat(lnk); err != nil || !fi.IsDir() {
		t.Fatal("parent folder should have been created at upload start")
	}
	// The attack: swap the real folder for a link to ../../bob.
	os.RemoveAll(lnk)
	if err := os.Symlink("../../bob", lnk); err != nil {
		t.Fatal(err)
	}
	rec := anna.patchChunk(id, 0, []byte("pwned"))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "invalid_path") {
		t.Fatalf("final chunk through planted symlink: %d %s", rec.Code, rec.Body.String())
	}
	if bobSecret(e) != "bob" {
		t.Fatal("bob's file was overwritten")
	}
	if _, err := os.Stat(filepath.Join(e.root, "Users", "bob", "pwned")); err == nil {
		t.Fatal("file written into bob's folder")
	}
	// The same for a brand-new upload: creation refuses the path outright.
	anna.expect(anna.do("POST", "/api/uploads", `{"sourceId":"demo","path":"sub/lnk/new.txt","size":1}`), 400, "invalid_path")
	// A dangling link is not a usable parent either.
	os.Remove(lnk)
	os.Symlink("../../nonexistent", lnk)
	anna.expect(anna.do("POST", "/api/uploads", `{"sourceId":"demo","path":"sub/lnk/new.txt","size":1}`), 404, "not_found")
}

// C1b: after sharing a folder, the member replaces it with a symlink to a
// sibling user's folder; the public link must stop working, not serve bob.
func TestC1ShareCannotFollowPlantedSymlink(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)
	os.MkdirAll(filepath.Join(e.root, "Users", "anna", "Docs"), 0o755)
	os.WriteFile(filepath.Join(e.root, "Users", "anna", "Docs", "a.txt"), []byte("a"), 0o644)

	m := anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"demo","path":"Docs"}`), 201, "")
	tok := m["token"].(string)
	e.anon().expect(pubGet(e, "/api/share/"+tok), 200, "")

	docs := filepath.Join(e.root, "Users", "anna", "Docs")
	os.RemoveAll(docs)
	os.Symlink("../bob", docs)
	e.anon().expect(pubGet(e, "/api/share/"+tok), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/"+tok+"/raw/bob.txt"), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/"+tok+"/raw"), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/"+tok+"/preview/bob.txt"), 404, "not_found")

	// A file share whose path becomes a link to another user's file.
	os.Remove(docs)
	os.WriteFile(filepath.Join(e.root, "Users", "anna", "f.txt"), []byte("f"), 0o644)
	m = anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"demo","path":"f.txt"}`), 201, "")
	ftok := m["token"].(string)
	os.Remove(filepath.Join(e.root, "Users", "anna", "f.txt"))
	os.Symlink("../bob/bob.txt", filepath.Join(e.root, "Users", "anna", "f.txt"))
	e.anon().expect(pubGet(e, "/api/share/"+ftok+"/raw"), 404, "not_found")

	// An admin's share of a folder that becomes a link inside the source
	// still works (admins may read everything), but never outside the source.
	m = admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna"}`), 201, "")
	atok := m["token"].(string)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "etc.txt"), []byte("outside"), 0o644)
	os.Symlink(outside, filepath.Join(e.root, "Users", "anna", "out"))
	e.anon().expect(pubGet(e, "/api/share/"+atok+"/raw/out/etc.txt"), 400, "invalid_path")
	e.anon().expect(pubGet(e, "/api/share/"+atok+"?path=out"), 400, "invalid_path")
}

// C1: trash restore through a symlink planted at the original location.
func TestC1TrashRestoreCannotFollowPlantedSymlink(t *testing.T) {
	e := newAuthEnvWith(t, true, false)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)
	anna.expect(anna.do("PUT", "/api/fs/demo/sub/x.txt", "mine"), 201, "")
	m := anna.expect(anna.do("DELETE", "/api/fs/demo/sub/x.txt", ""), 200, "")
	id := m["trashId"].(string)
	sub := filepath.Join(e.root, "Users", "anna", "sub")
	os.RemoveAll(sub)
	os.Symlink("../bob", sub)
	rec := anna.do("POST", "/api/trash/demo/"+id+"/restore", "")
	if rec.Code != 403 && rec.Code != 400 {
		t.Fatalf("restore through planted link: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(e.root, "Users", "bob", "x.txt")); err == nil {
		t.Fatal("restored into bob's folder")
	}
}

// C1: moving or copying symlinks through the API is refused.
func TestC1MoveCopySymlinkRefused(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)
	os.Symlink("../bob", filepath.Join(e.root, "Users", "anna", "lnk"))
	anna.expect(anna.do("PATCH", "/api/fs/demo/lnk", `{"action":"move","destination":"sub/lnk"}`), 400, "bad_request")
	anna.expect(anna.do("PATCH", "/api/fs/demo/lnk", `{"action":"copy","destination":"sub/lnk2"}`), 400, "bad_request")
	// The link is not listed (it escapes the view) and not resolvable.
	anna.expect(anna.do("GET", "/api/fs/demo/lnk", ""), 400, "invalid_path")
	m := anna.expect(anna.do("GET", "/api/fs/demo", ""), 200, "")
	for _, it := range m["items"].([]any) {
		if it.(map[string]any)["name"] == "lnk" {
			t.Error("escaping link listed")
		}
	}
	// Copying a folder containing a link drops the link.
	os.MkdirAll(filepath.Join(e.root, "Users", "anna", "tree"), 0o755)
	os.WriteFile(filepath.Join(e.root, "Users", "anna", "tree", "f.txt"), []byte("f"), 0o644)
	os.Symlink("../../bob", filepath.Join(e.root, "Users", "anna", "tree", "escape"))
	anna.expect(anna.do("PATCH", "/api/fs/demo/tree", `{"action":"copy","destination":"tree2"}`), 200, "")
	if _, err := os.Lstat(filepath.Join(e.root, "Users", "anna", "tree2", "escape")); !os.IsNotExist(err) {
		t.Error("link copied along with the tree")
	}
}

// C2: reserved folders cannot be reached through case variants, trailing
// dots or backslash tricks.
func TestC2ReservedAliases(t *testing.T) {
	e := newAuthEnvWith(t, true, false)
	admin := setupAdmin(e)
	m := admin.expect(admin.do("DELETE", "/api/fs/demo/hello.txt", ""), 200, "")
	id := m["trashId"].(string)
	// Sanity: the real trash folder exists on disk.
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-trash", id, "meta.json")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		code string
	}{
		{".FOLDSTOW-TRASH", "not_found"},
		{".FOLDSTOW-TRASH/" + id + "/meta.json", "not_found"},
		{".Foldstow-Trash/" + id + "/item", "not_found"},
		{".foldstow-trash./" + id + "/meta.json", "not_found"},
		{".foldstow-trash%20/" + id, "not_found"},
		{".FOLDSTOW-UPLOADS", "not_found"},
		{".FOLDSTOW-UPLOADS/x.part", "not_found"},
		{"x%5C..%5C.foldstow-trash%5C" + id + "%5Cmeta.json", "invalid_path"},
		{"..%5C.foldstow-trash", "invalid_path"},
	}
	for _, c := range cases {
		for _, ep := range []string{"/api/fs/demo/", "/api/raw/demo/"} {
			rec := admin.do("GET", ep+c.path, "")
			if rec.Code != 404 && rec.Code != 400 {
				t.Errorf("GET %s%s = %d %s", ep, c.path, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), c.code) {
				t.Errorf("GET %s%s body %s, want code %s", ep, c.path, rec.Body.String(), c.code)
			}
		}
	}
	// Writing into aliases is refused too (would plant part files / meta.json).
	admin.expect(admin.do("PUT", "/api/fs/demo/.FOLDSTOW-UPLOADS/evil.part", "x"), 404, "not_found")
	admin.expect(admin.do("PUT", "/api/fs/demo/.FOLDSTOW-TRASH/"+id+"/meta.json?overwrite=true", "{}"), 404, "not_found")
	admin.expect(admin.do("POST", "/api/fs/demo/.Foldstow-Trash", `{"type":"dir"}`), 404, "not_found")
	admin.expect(admin.do("PATCH", "/api/fs/demo/pic.png", `{"action":"move","destination":".FOLDSTOW-TRASH/x"}`), 404, "not_found")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":".FOLDSTOW-TRASH"}`), 404, "not_found")
	meta, _ := os.ReadFile(filepath.Join(e.root, ".foldstow-trash", id, "meta.json"))
	if string(meta) == "{}" {
		t.Fatal("meta.json was rewritten through an alias")
	}
}

// C3: download limits cannot be bypassed with ranges or HEAD, and limited
// shares are download-only.
func TestC3ShareDownloadLimitRules(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna","maxDownloads":2}`), 201, "")
	base := "/api/share/" + m["token"].(string)
	left := func() float64 {
		return e.anon().expect(pubGet(e, base), 200, "")["downloadsLeft"].(float64)
	}
	if info := e.anon().expect(pubGet(e, base), 200, ""); info["downloadOnly"] != true {
		t.Fatalf("downloadOnly missing: %v", info)
	}
	// Inline access (the old exploit path and the UI preview) is refused.
	e.anon().expect(pubGet(e, base+"/raw/anna.txt"), 403, "download_only")
	e.anon().expect(pubGet(e, base+"/raw/anna.txt", "Range", "bytes=-100000"), 403, "download_only")
	if left() != 2 {
		t.Fatal("refused requests must not count")
	}
	// HEAD never counts.
	head := &client{env: e}
	if rec := head.do("HEAD", base+"/raw/anna.txt?dl=1", ""); rec.Code != 200 {
		t.Fatalf("HEAD: %d", rec.Code)
	}
	if left() != 2 {
		t.Fatal("HEAD counted")
	}
	// Ranges are ignored on a limited share: every request is a whole,
	// counted download, so neither partial nor conditional ranges (the N1
	// bypasses: "bytes=1-" and "Range: bytes=1-1" + a mismatching If-Range)
	// can fetch the file for free.
	rec := pubGet(e, base+"/raw/anna.txt?dl=1", "Range", "bytes=1-")
	if rec.Code != 200 || rec.Body.String() != "anna" {
		t.Fatalf("range on limited share: %d %q", rec.Code, rec.Body.String())
	}
	if left() != 1 {
		t.Fatal("ranged request not counted")
	}
	rec = pubGet(e, base+"/raw/anna.txt?dl=1", "Range", "bytes=1-1", "If-Range", `"x"`)
	if rec.Code != 200 || rec.Body.String() != "anna" {
		t.Fatalf("if-range on limited share: %d %q", rec.Code, rec.Body.String())
	}
	e.anon().expect(pubGet(e, base), 404, "exhausted")
	e.anon().expect(pubGet(e, base+"/raw/anna.txt?dl=1"), 410, "exhausted")
	// Thumbnails never counted and stay allowed on a limited share.
	admin.expect(admin.do("PATCH", "/api/shares/1", `{"maxDownloads":5}`), 200, "")
	writeTestPNG(t, filepath.Join(e.root, "Users", "anna", "p.png"))
	if rec := pubGet(e, base+"/preview/p.png?size=128"); rec.Code != 200 {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	if left() != 3 {
		t.Fatalf("preview counted: left=%v", left())
	}
	// Zip downloads count once, also with a Range header.
	if rec := pubGet(e, base+"/raw", "Range", "bytes=-10"); rec.Code != 200 {
		t.Fatalf("zip: %d", rec.Code)
	}
	if left() != 2 {
		t.Fatal("zip not counted exactly once")
	}
	// Unlimited shares keep inline previews.
	m = admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna"}`), 201, "")
	open := "/api/share/" + m["token"].(string)
	if info := e.anon().expect(pubGet(e, open), 200, ""); info["downloadOnly"] != false {
		t.Error("unlimited share must not be download-only")
	}
	if rec := pubGet(e, open+"/raw/anna.txt"); rec.Code != 200 {
		t.Errorf("inline on unlimited share: %d", rec.Code)
	}
}

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{200, 30, 30, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Hidden entries never leave through a share.
func TestShareHidesDotfiles(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	dir := filepath.Join(e.root, "Users", "anna")
	os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1"), 0o644)
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]"), 0o644)
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna"}`), 201, "")
	base := "/api/share/" + m["token"].(string)
	info := e.anon().expect(pubGet(e, base), 200, "")
	for _, it := range info["items"].([]any) {
		if strings.HasPrefix(it.(map[string]any)["name"].(string), ".") {
			t.Errorf("hidden entry listed: %v", it)
		}
	}
	e.anon().expect(pubGet(e, base+"/raw/.env"), 404, "not_found")
	e.anon().expect(pubGet(e, base+"/raw/.git/config"), 404, "not_found")
	e.anon().expect(pubGet(e, base+"?path=.git"), 404, "not_found")
	e.anon().expect(pubGet(e, base+"/preview/.env"), 404, "not_found")
	rec := pubGet(e, base+"/raw")
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "/.") {
			t.Errorf("zip contains hidden entry %s", f.Name)
		}
	}
	// The owner still sees them through the authenticated API.
	admin.expect(admin.do("GET", "/api/raw/demo/Users/anna/.env", ""), 200, "")
}

// C5: every segment is validated and zip names are sanitised.
func TestC5SegmentsAndZipNames(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	admin.expect(admin.do("POST", "/api/fs/demo/..%5C..%5Cevil/sub", `{"type":"dir"}`), 400, "invalid_path")
	admin.expect(admin.do("PUT", "/api/fs/demo/a%5Cb/c.txt", "x"), 400, "invalid_path")
	admin.expect(admin.do("POST", "/api/fs/demo/ctl%01name", `{"type":"dir"}`), 400, "invalid_path")
	admin.expect(admin.do("PATCH", "/api/fs/demo/hello.txt", `{"action":"move","destination":"x\\y/hello.txt"}`), 400, "")
	entries, _ := os.ReadDir(e.root)
	for _, en := range entries {
		if strings.Contains(en.Name(), `\`) {
			t.Errorf("folder with backslash created: %q", en.Name())
		}
	}
	cases := map[[2]string]string{
		{"top", `..\..\evil\sub`}:       "top/.._.._evil_sub",
		{"top", "a/../b"}:               "top/a/b",
		{"top", "a/./b"}:                "top/a/b",
		{"top", "x\x01y/z"}:             "top/x_y/z",
		{"t\\p", "f"}:                   "t_p/f",
		{"top", "normal/Ø-tur 2026.md"}: "top/normal/Ø-tur 2026.md",
		{"top", "../../etc/passwd"}:     "top/etc/passwd",
	}
	for in, want := range cases {
		if got := zipEntryName(in[0], in[1]); got != want {
			t.Errorf("zipEntryName(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// C6: error bodies never contain server paths.
func TestC6NoServerPathsInErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	locked := filepath.Join(e.root, "Users", "anna", "locked.txt")
	os.WriteFile(locked, []byte("x"), 0o000)
	t.Cleanup(func() { os.Chmod(locked, 0o644) })
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna"}`), 201, "")
	base := "/api/share/" + m["token"].(string)
	for _, target := range []string{"/api/raw/demo/Users/anna/locked.txt", base + "/raw/locked.txt"} {
		rec := pubGet(e, target)
		if target[:8] == "/api/raw" {
			rec = admin.do("GET", target, "")
		}
		if rec.Code != 403 {
			t.Errorf("%s: %d", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), e.root) || strings.Contains(rec.Body.String(), "locked.txt") || strings.Contains(rec.Body.String(), "open ") {
			t.Errorf("%s leaks details: %s", target, rec.Body.String())
		}
	}
	// A move whose destination folder is unwritable.
	ro := filepath.Join(e.root, "Users", "anna", "ro")
	os.Mkdir(ro, 0o500)
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	rec := admin.do("PATCH", "/api/fs/demo/hello.txt", `{"action":"move","destination":"Users/anna/ro/hello.txt"}`)
	if rec.Code != 403 || strings.Contains(rec.Body.String(), e.root) {
		t.Errorf("move into unwritable: %d %s", rec.Code, rec.Body.String())
	}
}

// C7: failed logins are limited per (IP, username) with a looser per-IP cap;
// successes do not count; proxy headers only count from trusted peers.
func TestC7LoginRateLimits(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"carl","password":"carlpass1","grants":[]}`), 201, "")
	attacker := e.anon()
	for i := 0; i < 10; i++ {
		attacker.expect(attacker.login("admin", "wrong"), 401, "invalid_credentials")
	}
	attacker.expect(attacker.login("admin", "wrong"), 429, "rate_limited")
	// The same IP can still log in as another user with the right password.
	carl := e.anon()
	carl.expect(carl.login("carl", "carlpass1"), 200, "")
	// Successes never count: many logins in a row stay fine.
	for i := 0; i < 15; i++ {
		c := e.anon()
		c.expect(c.login("carl", "carlpass1"), 200, "")
	}
	// A different IP is not affected by admin's lockout.
	other := e.anon()
	other.peer = "192.168.0.99:1"
	other.expect(other.login("admin", "admin1234"), 200, "")
	// The per-IP cap (30 failures) blocks everything from that IP.
	for i := 0; i < 30; i++ {
		spray := e.anon()
		spray.peer = "192.168.0.77:1"
		spray.login("user"+strconv.Itoa(i), "wrong")
	}
	spray := e.anon()
	spray.peer = "192.168.0.77:1"
	spray.expect(spray.login("carl", "carlpass1"), 429, "rate_limited")

	// Without trusted proxies, X-Forwarded-For is ignored: the peer's bucket.
	for i := 0; i < 10; i++ {
		c := e.anon()
		c.peer = "192.168.0.50:1"
		c.do("POST", "/api/auth/login", `{"username":"victim","password":"wrong"}`, "X-Forwarded-For", "10.9.9."+strconv.Itoa(i))
	}
	c := e.anon()
	c.peer = "192.168.0.50:1"
	c.expect(c.do("POST", "/api/auth/login", `{"username":"victim","password":"wrong"}`, "X-Forwarded-For", "10.9.9.200"), 429, "rate_limited")

	// With the peer trusted, each forwarded client has its own bucket.
	e2 := newAuthEnvOpts(t, envOpts{trustedProxies: []string{"192.168.0.0/16"}})
	setupAdmin(e2)
	for i := 0; i < 10; i++ {
		c := e2.anon()
		c.do("POST", "/api/auth/login", `{"username":"victim","password":"wrong"}`, "X-Forwarded-For", "203.0.113.1")
	}
	c = e2.anon()
	c.expect(c.do("POST", "/api/auth/login", `{"username":"victim","password":"wrong"}`, "X-Forwarded-For", "203.0.113.1"), 429, "rate_limited")
	c = e2.anon()
	c.expect(c.do("POST", "/api/auth/login", `{"username":"victim","password":"wrong"}`, "X-Forwarded-For", "203.0.113.2"), 401, "invalid_credentials")
}

// C8: share tokens and submitted usernames do not appear in the log.
func TestC8LogRedaction(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	e := newAuthEnvOpts(t, envOpts{logger: logger})
	admin := setupAdmin(e)
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna"}`), 201, "")
	tok := m["token"].(string)
	pubGet(e, "/api/share/"+tok+"/raw/anna.txt")
	pubGet(e, "/api/share/"+tok)
	e.anon().login("SneakyUser-Name-123", "wrong")
	logs := buf.String()
	if strings.Contains(logs, tok) {
		t.Error("share token logged")
	}
	if !strings.Contains(logs, "/api/share/<redacted>/raw/anna.txt") {
		t.Errorf("redacted path missing from log: %s", logs)
	}
	if strings.Contains(strings.ToLower(logs), "sneakyuser") {
		t.Error("submitted username logged verbatim")
	}
	if !strings.Contains(logs, "login failed") || !strings.Contains(logs, "h:") {
		t.Errorf("failed login should be logged with a hash: %s", logs)
	}
}

// S1: first-run setup only from private addresses unless opted in.
func TestS1SetupOrigin(t *testing.T) {
	e := newAuthEnv(t)
	pub := e.anon()
	pub.peer = "203.0.113.9:4"
	pub.expect(pub.do("POST", "/api/auth/setup", `{"username":"evil","password":"evilevil1"}`), 403, "setup_forbidden")
	if n, _ := e.store.CountUsers(ctxBackground); n != 0 {
		t.Fatal("public setup created a user")
	}
	for _, peer := range []string{"127.0.0.1:1", "[::1]:1", "10.1.1.1:1", "172.16.0.5:1", "100.64.3.3:1", "[fd00::5]:1"} {
		e := newAuthEnv(t)
		c := e.anon()
		c.peer = peer
		c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")
	}
	// Opt-in allows public setup.
	e2 := newAuthEnvOpts(t, envOpts{publicSetup: true})
	c := e2.anon()
	c.peer = "203.0.113.9:4"
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")
	// Behind a trusted proxy the forwarded address decides.
	e3 := newAuthEnvOpts(t, envOpts{trustedProxies: []string{"10.0.0.1"}})
	c = e3.anon()
	c.peer = "10.0.0.1:1"
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`, "X-Forwarded-For", "203.0.113.9"), 403, "setup_forbidden")
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`, "X-Forwarded-For", "192.168.1.20"), 201, "")
	// N2: behind a reverse proxy that is NOT configured as trusted, the peer
	// looks local (loopback, Docker network) although the visitor may be on the
	// internet. Any forwarding header then refuses setup.
	for _, h := range [][2]string{
		{"X-Forwarded-For", "8.8.8.8"},
		{"X-Real-IP", "8.8.8.8"},
		{"Forwarded", "for=8.8.8.8"},
		{"X-Forwarded-Proto", "https"},
	} {
		e4 := newAuthEnv(t)
		c := e4.anon()
		c.peer = "127.0.0.1:1"
		c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`, h[0], h[1]), 403, "setup_forbidden")
		if n, _ := e4.store.CountUsers(ctxBackground); n != 0 {
			t.Fatalf("setup through untrusted proxy (%s) created a user", h[0])
		}
	}
}

// S2/S3: cache headers, script-like types as text, Sec-Fetch-Dest.
func TestS2S3RawResponseHardening(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	os.WriteFile(filepath.Join(e.root, "app.js"), []byte("alert(1)"), 0o644)
	os.WriteFile(filepath.Join(e.root, "mod.mjs"), []byte("export{}"), 0o644)
	os.WriteFile(filepath.Join(e.root, "m.wasm"), []byte("\x00asm"), 0o644)
	rec := admin.do("GET", "/api/raw/demo/hello.txt", "")
	if rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("raw Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	for _, f := range []string{"app.js", "mod.mjs", "m.wasm"} {
		rec = admin.do("GET", "/api/raw/demo/"+f, "")
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("%s served as %q", f, ct)
		}
	}
	for _, dest := range []string{"script", "worker", "sharedworker", "serviceworker", "style"} {
		rec = admin.do("GET", "/api/raw/demo/hello.txt", "", "Sec-Fetch-Dest", dest)
		if rec.Code != 403 {
			t.Errorf("Sec-Fetch-Dest %s: %d", dest, rec.Code)
		}
	}
	for _, dest := range []string{"document", "image", "video", "empty", ""} {
		rec = admin.do("GET", "/api/raw/demo/hello.txt", "", "Sec-Fetch-Dest", dest)
		if rec.Code != 200 {
			t.Errorf("Sec-Fetch-Dest %q: %d", dest, rec.Code)
		}
	}
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":""}`), 201, "")
	base := "/api/share/" + m["token"].(string)
	rec = pubGet(e, base+"/raw/app.js")
	if rec.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("share raw headers: %v", rec.Header())
	}
	if rec = pubGet(e, base+"/raw/hello.txt", "Sec-Fetch-Dest", "script"); rec.Code != 403 {
		t.Errorf("share raw as script: %d", rec.Code)
	}
}

// S7: unlock cookies expire server-side and short passwords are refused.
func TestS7UnlockCookieExpiry(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna","password":"abc"}`), 400, "bad_request")
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna","password":"abcd"}`), 201, "")
	base := "/api/share/" + m["token"].(string)
	v := &client{env: e, csrf: true}
	rec := v.do("POST", base+"/unlock", `{"password":"abcd"}`)
	v.expect(rec, 204, "")
	ck := rec.Result().Cookies()[0]
	exp, mac, ok := strings.Cut(ck.Value, ".")
	if !ok || len(mac) != 64 {
		t.Fatalf("cookie value = %q", ck.Value)
	}
	expUnix, _ := strconv.ParseInt(exp, 10, 64)
	if d := time.Until(time.Unix(expUnix, 0)); d < 23*time.Hour || d > 25*time.Hour {
		t.Errorf("expiry %v from now", d)
	}
	if info := e.anon().expect(pubGet(e, base, "Cookie", ck.String()), 200, ""); info["locked"] != false {
		t.Fatal("fresh cookie should unlock")
	}
	// Tampered expiry is rejected.
	forged := &http.Cookie{Name: ck.Name, Value: strconv.FormatInt(expUnix+86400*30, 10) + "." + mac}
	if info := e.anon().expect(pubGet(e, base, "Cookie", forged.String()), 200, ""); info["locked"] != true {
		t.Error("tampered expiry accepted")
	}
	// Past the expiry the server locks again, whatever the browser kept.
	h := e.h.(*Handler)
	h.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if info := e.anon().expect(pubGet(e, base, "Cookie", ck.String()), 200, ""); info["locked"] != true {
		t.Error("expired cookie accepted")
	}
}

// S8: admin mutations need a browser session; admin password reset revokes
// the user's tokens.
func TestS8AdminMutationsNeedSession(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	m := admin.expect(admin.do("POST", "/api/auth/tokens", `{"name":"w","scope":"write"}`), 201, "")
	wt := &client{env: e, bearer: m["secret"].(string)}
	wt.expect(wt.do("GET", "/api/admin/users", ""), 200, "")
	wt.expect(wt.do("POST", "/api/admin/users", `{"username":"evil","password":"evilevil1","role":"admin"}`), 403, "forbidden")
	wt.expect(wt.do("PATCH", "/api/admin/users/1", `{"password":"hijacked1"}`), 403, "forbidden")
	wt.expect(wt.do("DELETE", "/api/admin/users/1", ""), 403, "forbidden")
	// The token still works for files.
	wt.expect(wt.do("GET", "/api/fs/demo", ""), 200, "")

	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"carl","password":"carlpass1","grants":[{"sourceId":"demo","level":"write","path":""}]}`), 201, "")
	carl := e.anon()
	carl.expect(carl.login("carl", "carlpass1"), 200, "")
	m = carl.expect(carl.do("POST", "/api/auth/tokens", `{"name":"t","scope":"read"}`), 201, "")
	ct := &client{env: e, bearer: m["secret"].(string)}
	ct.expect(ct.do("GET", "/api/auth/me", ""), 200, "")
	// Carl's own password change keeps his token.
	carl.expect(carl.do("PATCH", "/api/auth/me", `{"password":"carlpass2","currentPassword":"carlpass1"}`), 200, "")
	ct.expect(ct.do("GET", "/api/auth/me", ""), 200, "")
	// An admin reset revokes it.
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"password":"resetpass1"}`), 200, "")
	ct.expect(ct.do("GET", "/api/auth/me", ""), 401, "unauthorized")
}

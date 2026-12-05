package api

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/daprior/foldstow/internal/source"
	"github.com/daprior/foldstow/internal/trash"
)

// setupAdmin runs first-run setup and returns the admin client.
func setupAdmin(e *authEnv) *client {
	c := e.anon()
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")
	return c
}

// createAnna makes the scoped member (write on demo under Users/anna).
func createAnna(e *authEnv, admin *client) *client {
	admin.expect(admin.do("POST", "/api/admin/users",
		`{"username":"anna","password":"annapass1","grants":[{"sourceId":"demo","level":"write","path":"Users/anna"}]}`), 201, "")
	anna := e.anon()
	anna.expect(anna.login("anna", "annapass1"), 200, "")
	return anna
}

func TestSharesCreateListPatch(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)

	// Admin shares a folder (base path).
	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna/"}`), 201, "")
	tok := m["token"].(string)
	if len(tok) != 22 || m["url"] != "/share/"+tok || m["path"] != "Users/anna" || m["name"] != "anna" || m["isDir"] != true ||
		m["hasPassword"] != false || m["downloads"].(float64) != 0 || m["disabled"] != false || m["expiresAt"] != nil || m["maxDownloads"] != nil {
		t.Errorf("admin share = %v", m)
	}
	if cb := m["createdBy"].(map[string]any); cb["username"] != "admin" || cb["id"].(float64) != 1 {
		t.Errorf("createdBy = %v", cb)
	}
	// Member shares "sub": stored as Users/anna/sub, shown to her as "sub".
	m = anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"demo","path":"sub"}`), 201, "")
	if m["path"] != "sub" || m["name"] != "sub" || m["createdBy"].(map[string]any)["username"] != "anna" {
		t.Errorf("anna share = %v", m)
	}
	annaShareID := int(m["id"].(float64))
	// Whole-source share (path "") is named after the source.
	m = admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":""}`), 201, "")
	if m["name"] != "Demo" || m["path"] != "" {
		t.Errorf("root share = %v", m)
	}

	// Lists: own vs all.
	m = anna.expect(anna.do("GET", "/api/shares", ""), 200, "")
	if l := m["shares"].([]any); len(l) != 1 || l[0].(map[string]any)["path"] != "sub" {
		t.Errorf("anna list = %v", l)
	}
	m = admin.expect(admin.do("GET", "/api/shares", ""), 200, "")
	if len(m["shares"].([]any)) != 2 {
		t.Errorf("admin own list = %v", m)
	}
	m = admin.expect(admin.do("GET", "/api/shares?all=1", ""), 200, "")
	all := m["shares"].([]any)
	if len(all) != 3 {
		t.Fatalf("all = %v", all)
	}
	found := false
	for _, s := range all {
		if sm := s.(map[string]any); sm["createdBy"].(map[string]any)["username"] == "anna" {
			found = true
			if sm["path"] != "Users/anna/sub" {
				t.Errorf("admin sees base path, got %v", sm["path"])
			}
		}
	}
	if !found {
		t.Error("anna's share missing from all=1")
	}
	anna.expect(anna.do("GET", "/api/shares?all=1", ""), 403, "forbidden")

	// Validation.
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"nope","path":""}`), 404, "unknown_source")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"missing.txt"}`), 404, "not_found")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"../x"}`), 400, "invalid_path")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":".foldstow-trash"}`), 404, "not_found")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"","password":""}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"","expiresAt":"2000-01-01T00:00:00Z"}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"","expiresAt":"soon"}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"","maxDownloads":0}`), 400, "bad_request")
	anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"ro","path":""}`), 404, "unknown_source")
	anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"demo","path":"../bob"}`), 400, "invalid_path")

	// Tokens: read scope cannot manage, write scope can.
	m = admin.expect(admin.do("POST", "/api/auth/tokens", `{"name":"r","scope":"read"}`), 201, "")
	rt := &client{env: e, bearer: m["secret"].(string)}
	rt.expect(rt.do("POST", "/api/shares", `{"sourceId":"demo","path":""}`), 403, "forbidden")
	rt.expect(rt.do("GET", "/api/shares", ""), 200, "")
	m = admin.expect(admin.do("POST", "/api/auth/tokens", `{"name":"w","scope":"write"}`), 201, "")
	wt := &client{env: e, bearer: m["secret"].(string)}
	wt.expect(wt.do("POST", "/api/shares", `{"sourceId":"demo","path":"hello.txt"}`), 201, "")

	// PATCH: add password, expiry, limit, disable; remove with null.
	p := "/api/shares/" + itoa(annaShareID)
	m = anna.expect(anna.do("PATCH", p, `{"password":"secret","expiresAt":"2999-01-01T00:00:00Z","maxDownloads":5}`), 200, "")
	if m["hasPassword"] != true || m["expiresAt"] == nil || m["maxDownloads"].(float64) != 5 {
		t.Errorf("patched = %v", m)
	}
	m = anna.expect(anna.do("PATCH", p, `{"password":null,"expiresAt":null,"maxDownloads":null,"disabled":true}`), 200, "")
	if m["hasPassword"] != false || m["expiresAt"] != nil || m["maxDownloads"] != nil || m["disabled"] != true {
		t.Errorf("cleared = %v", m)
	}
	anna.expect(anna.do("PATCH", p, `{"password":""}`), 400, "bad_request")
	anna.expect(anna.do("PATCH", p, `{"maxDownloads":0}`), 400, "bad_request")
	anna.expect(anna.do("PATCH", p, `{"bogus":1}`), 400, "bad_request")
	anna.expect(anna.do("PATCH", p, `{"disabled":"yes"}`), 400, "bad_request")
	// Ownership: anna cannot touch the admin's share; admin can touch hers.
	adminShare := "/api/shares/1"
	anna.expect(anna.do("PATCH", adminShare, `{"disabled":true}`), 404, "not_found")
	anna.expect(anna.do("DELETE", adminShare, ""), 404, "not_found")
	admin.expect(admin.do("PATCH", p, `{"disabled":false}`), 200, "")
	admin.expect(admin.do("DELETE", p, ""), 204, "")
	admin.expect(admin.do("DELETE", p, ""), 404, "not_found")
	admin.expect(admin.do("DELETE", "/api/shares/abc", ""), 404, "not_found")
	// Unauthenticated → 401.
	e.anon().expect(e.anon().do("GET", "/api/shares", ""), 401, "unauthorized")
}

func pubGet(e *authEnv, target string, hdr ...string) *httptest.ResponseRecorder {
	c := &client{env: e}
	return c.do("GET", target, "", hdr...)
}

func TestSharePublicAccess(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	// A PNG inside the shared folder for previews.
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	var buf bytes.Buffer
	png.Encode(&buf, img)
	os.WriteFile(filepath.Join(e.root, "Users", "anna", "pic.png"), buf.Bytes(), 0o644)

	m := admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"Users/anna","maxDownloads":3}`), 201, "")
	tok := m["token"].(string)
	base := "/api/share/" + tok

	// Info: directory with items, path confined.
	m = e.anon().expect(pubGet(e, base), 200, "")
	if m["name"] != "anna" || m["isDir"] != true || m["locked"] != false || m["downloadsLeft"].(float64) != 3 || m["path"] != "" || m["expiresAt"] != nil {
		t.Errorf("info = %v", m)
	}
	names := map[string]bool{}
	for _, it := range m["items"].([]any) {
		im := it.(map[string]any)
		names[im["name"].(string)] = true
		if strings.HasPrefix(im["path"].(string), "Users/") {
			t.Errorf("item paths must be share-relative: %v", im["path"])
		}
	}
	if !names["anna.txt"] || !names["sub"] || !names["pic.png"] {
		t.Errorf("items = %v", names)
	}
	m = e.anon().expect(pubGet(e, base+"?path=sub"), 200, "")
	if m["path"] != "sub" || len(m["items"].([]any)) != 0 {
		t.Errorf("sub info = %v", m)
	}
	e.anon().expect(pubGet(e, base+"?path=../bob"), 400, "invalid_path")
	e.anon().expect(pubGet(e, base+"?path=.."), 400, "invalid_path")
	e.anon().expect(pubGet(e, base+"?path=nope"), 404, "not_found")
	e.anon().expect(pubGet(e, base+"?path=anna.txt"), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/doesnotexist"), 404, "not_found")
	// Public endpoints need no CSRF header and no auth; lastAccessAt gets set.
	m = admin.expect(admin.do("GET", "/api/shares", ""), 200, "")
	if m["shares"].([]any)[0].(map[string]any)["lastAccessAt"] == nil {
		t.Error("lastAccessAt should be set after a public hit")
	}

	// A limited share is download-only: inline access is refused, downloads
	// are counted once each, and ranges are ignored.
	if m := e.anon().expect(pubGet(e, base), 200, ""); m["downloadOnly"] != true {
		t.Fatalf("downloadOnly = %v", m["downloadOnly"])
	}
	e.anon().expect(pubGet(e, base+"/raw/anna.txt"), 403, "download_only")
	rec := pubGet(e, base+"/raw/anna.txt?dl=1")
	if rec.Code != 200 || rec.Body.String() != "anna" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("raw: %d %q", rec.Code, rec.Body.String())
	}
	// Ranges are ignored on a limited share (whole file, counted).
	rec = pubGet(e, base+"/raw/anna.txt?dl=1", "Range", "bytes=1-2")
	if rec.Code != 200 || rec.Body.String() != "anna" {
		t.Errorf("range on limited share: %d %q", rec.Code, rec.Body.String())
	}
	m = e.anon().expect(pubGet(e, base), 200, "")
	if m["downloadsLeft"].(float64) != 1 {
		t.Errorf("downloadsLeft after 2 counted downloads = %v", m["downloadsLeft"])
	}
	// Preview does not count.
	rec = pubGet(e, base+"/preview/pic.png?size=128")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("preview: %d %s", rec.Code, rec.Body.String())
	}
	e.anon().expect(pubGet(e, base+"/preview/anna.txt"), 415, "unsupported")
	e.anon().expect(pubGet(e, base+"/preview/../hello.txt"), 400, "invalid_path")
	// Confinement on raw.
	e.anon().expect(pubGet(e, base+"/raw/../hello.txt"), 400, "invalid_path")
	e.anon().expect(pubGet(e, base+"/raw/..%2Fhello.txt"), 400, "invalid_path")
	e.anon().expect(pubGet(e, base+"/raw/nope.txt"), 404, "not_found")
	// Zip of a sub folder counts the third download, then exhausted.
	rec = pubGet(e, base+"/raw/sub")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" || rec.Header().Get("Content-Disposition") != `attachment; filename="sub.zip"` {
		t.Fatalf("zip: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	if _, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err != nil {
		t.Error(err)
	}
	e.anon().expect(pubGet(e, base+"/raw/anna.txt?dl=1"), 410, "exhausted")
	e.anon().expect(pubGet(e, base), 404, "exhausted")
	e.anon().expect(pubGet(e, base+"/preview/pic.png"), 404, "not_found")
	// Raise the limit: works again; the whole share as zip.
	admin.expect(admin.do("PATCH", "/api/shares/1", `{"maxDownloads":null}`), 200, "")
	rec = pubGet(e, base+"/raw")
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != `attachment; filename="anna.zip"` {
		t.Errorf("root zip: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	zr, _ := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "anna/") {
			t.Errorf("zip entry %q should be under anna/", f.Name)
		}
	}

	// File share: only the empty path works; info has size and no items.
	m = admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"hello.txt"}`), 201, "")
	ftok := m["token"].(string)
	m = e.anon().expect(pubGet(e, "/api/share/"+ftok), 200, "")
	if m["isDir"] != false || m["size"].(float64) != 20 || m["name"] != "hello.txt" || m["mime"] != "text/plain" {
		t.Errorf("file info = %v", m)
	}
	if _, has := m["items"]; has {
		t.Error("file share must not have items")
	}
	rec = pubGet(e, "/api/share/"+ftok+"/raw")
	if rec.Code != 200 || rec.Body.String() != "top secret top-level" {
		t.Errorf("file raw: %d %q", rec.Code, rec.Body.String())
	}
	e.anon().expect(pubGet(e, "/api/share/"+ftok+"/raw/other.txt"), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/"+ftok+"?path=x"), 200, "") // path ignored for files
	e.anon().expect(pubGet(e, "/api/share/"+ftok+"/preview"), 415, "unsupported")

	// Disabled → 404 not_found. Deleted → 404.
	admin.expect(admin.do("PATCH", "/api/shares/2", `{"disabled":true}`), 200, "")
	e.anon().expect(pubGet(e, "/api/share/"+ftok), 404, "not_found")
	e.anon().expect(pubGet(e, "/api/share/"+ftok+"/raw"), 404, "not_found")
	admin.expect(admin.do("DELETE", "/api/shares/2", ""), 204, "")
	e.anon().expect(pubGet(e, "/api/share/"+ftok), 404, "not_found")

	// Expiry: create with a very short expiry and wait it out.
	soon := time.Now().Add(1200 * time.Millisecond).UTC().Format(time.RFC3339Nano)
	m = admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":"hello.txt","expiresAt":"`+soon+`"}`), 201, "")
	etok := m["token"].(string)
	e.anon().expect(pubGet(e, "/api/share/"+etok), 200, "")
	time.Sleep(1300 * time.Millisecond)
	e.anon().expect(pubGet(e, "/api/share/"+etok), 404, "expired")
	e.anon().expect(pubGet(e, "/api/share/"+etok+"/raw"), 404, "not_found")
}

func TestSharePasswordAndCreatorChecks(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)

	m := anna.expect(anna.do("POST", "/api/shares", `{"sourceId":"demo","path":"","password":"open sesame"}`), 201, "")
	tok := m["token"].(string)
	base := "/api/share/" + tok

	// Locked: limited info, no raw/preview.
	m = e.anon().expect(pubGet(e, base), 200, "")
	if m["locked"] != true || m["name"] != "anna" {
		t.Errorf("locked info = %v", m)
	}
	for _, k := range []string{"items", "size", "path"} {
		if _, has := m[k]; has {
			t.Errorf("locked info must not include %s", k)
		}
	}
	e.anon().expect(pubGet(e, base+"/raw/anna.txt"), 401, "locked")
	e.anon().expect(pubGet(e, base+"/preview/anna.txt"), 401, "locked")

	// Unlock: wrong, then right → cookie.
	v := &client{env: e}
	// Unlock is a public POST: it needs the CSRF header like login does.
	v.expect(v.do("POST", base+"/unlock", `{"password":"open sesame"}`), 403, "csrf")
	v.csrf = true
	v.expect(v.do("POST", base+"/unlock", `{"password":"nope"}`), 401, "invalid_password")
	v.expect(v.do("POST", base+"/unlock", `garbage`), 400, "bad_request")
	rec := v.do("POST", base+"/unlock", `{"password":"open sesame"}`)
	v.expect(rec, 204, "")
	cks := rec.Result().Cookies()
	if len(cks) != 1 || cks[0].Name != "foldstow_share_"+tok || !cks[0].HttpOnly || cks[0].SameSite != http.SameSiteLaxMode || cks[0].MaxAge != 86400 || cks[0].Path != "/" || !strings.Contains(cks[0].Value, ".") {
		t.Fatalf("unlock cookie = %+v", cks)
	}
	unlock := cks[0]
	m = e.anon().expect(pubGet(e, base, "Cookie", unlock.String()), 200, "")
	if m["locked"] != false || m["items"] == nil {
		t.Errorf("unlocked info = %v", m)
	}
	rec = pubGet(e, base+"/raw/anna.txt", "Cookie", unlock.String())
	if rec.Code != 200 {
		t.Errorf("unlocked raw: %d", rec.Code)
	}
	// A forged cookie value does not unlock.
	forged := &http.Cookie{Name: unlock.Name, Value: "9999999999." + strings.Repeat("0", 64)}
	m = e.anon().expect(pubGet(e, base, "Cookie", forged.String()), 200, "")
	if m["locked"] != true {
		t.Error("forged cookie must not unlock")
	}
	// Changing the password invalidates old cookies; removing it opens the share.
	anna.expect(anna.do("PATCH", "/api/shares/1", `{"password":"changed"}`), 200, "")
	m = e.anon().expect(pubGet(e, base, "Cookie", unlock.String()), 200, "")
	if m["locked"] != true {
		t.Error("old cookie must stop working after a password change")
	}
	anna.expect(anna.do("PATCH", "/api/shares/1", `{"password":null}`), 200, "")
	m = e.anon().expect(pubGet(e, base), 200, "")
	if m["locked"] != false {
		t.Error("share without password must be open")
	}
	v.expect(v.do("POST", base+"/unlock", `{"password":"whatever"}`), 204, "") // no-op

	// Unlock is rate limited (shared 10/min bucket per IP; this client IP has
	// already made some attempts above).
	anna.expect(anna.do("PATCH", "/api/shares/1", `{"password":"pw"}`), 400, "bad_request") // min 4 chars (S7)
	anna.expect(anna.do("PATCH", "/api/shares/1", `{"password":"pw12"}`), 200, "")
	limited := false
	for i := 0; i < 12; i++ {
		rec := v.do("POST", base+"/unlock", `{"password":"wrong"}`)
		if rec.Code == 429 {
			limited = true
			break
		}
		if rec.Code != 401 {
			t.Fatalf("attempt %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if !limited {
		t.Error("unlock should be rate limited")
	}

	// Creator checks: grant narrowed below the shared path → 404; disabled → 404.
	anna.expect(anna.do("PATCH", "/api/shares/1", `{"password":null}`), 200, "")
	e.anon().expect(pubGet(e, base), 200, "")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[{"sourceId":"demo","level":"read","path":"Users/anna/sub"}]}`), 200, "")
	e.anon().expect(pubGet(e, base), 404, "not_found")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[{"sourceId":"demo","level":"read","path":""}]}`), 200, "")
	e.anon().expect(pubGet(e, base), 200, "") // read grant covering the path is enough
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[]}`), 200, "")
	e.anon().expect(pubGet(e, base), 404, "not_found")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[{"sourceId":"demo","level":"write","path":""}],"disabled":true}`), 200, "")
	e.anon().expect(pubGet(e, base), 404, "not_found")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"disabled":false}`), 200, "")
	e.anon().expect(pubGet(e, base), 200, "")
	// Deleting the creator removes the share.
	admin.expect(admin.do("DELETE", "/api/admin/users/2", ""), 204, "")
	e.anon().expect(pubGet(e, base), 404, "not_found")
}

func TestSharesModeNone(t *testing.T) {
	e := newAuthEnvWith(t, false, true)
	c := e.anon()
	m := c.expect(c.do("POST", "/api/shares", `{"sourceId":"demo","path":"hello.txt"}`), 201, "")
	if m["createdBy"].(map[string]any)["username"] != "anonymous" {
		t.Errorf("mode none creator = %v", m["createdBy"])
	}
	rec := pubGet(e, "/api/share/"+m["token"].(string)+"/raw")
	if rec.Code != 200 || rec.Body.String() != "top secret top-level" {
		t.Errorf("mode none public raw: %d", rec.Code)
	}
	m = c.expect(c.do("GET", "/api/shares", ""), 200, "")
	if len(m["shares"].([]any)) != 1 {
		t.Errorf("mode none list = %v", m)
	}
}

func TestTrashFlow(t *testing.T) {
	e := newAuthEnvWith(t, true, false)
	admin := setupAdmin(e)
	anna := createAnna(e, admin)

	m := admin.expect(admin.do("GET", "/api/auth/status", ""), 200, "")
	if tr := m["trash"].(map[string]any); tr["enabled"] != true || tr["retentionDays"].(float64) != 30 {
		t.Errorf("status trash = %v", tr)
	}

	// Delete a file → trash.
	m = admin.expect(admin.do("DELETE", "/api/fs/demo/hello.txt", ""), 200, "")
	id := m["trashId"].(string)
	if !trash.ValidID(id) {
		t.Fatalf("trashId = %q", id)
	}
	if _, err := os.Stat(filepath.Join(e.root, "hello.txt")); !os.IsNotExist(err) {
		t.Error("file should be gone from its place")
	}
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-trash", id, "item")); err != nil {
		t.Error("item should be in the trash folder")
	}
	// Hidden everywhere.
	admin.expect(admin.do("GET", "/api/fs/demo/.foldstow-trash", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/fs/demo/.foldstow-trash/"+id+"/item", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/raw/demo/.foldstow-trash/"+id+"/item", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/preview/demo/.foldstow-trash/"+id+"/item", ""), 404, "not_found")
	admin.expect(admin.do("POST", "/api/fs/demo/.foldstow-trash/x", `{"type":"dir"}`), 404, "not_found")
	m = admin.expect(admin.do("GET", "/api/fs/demo", ""), 200, "")
	for _, it := range m["items"].([]any) {
		if it.(map[string]any)["name"] == ".foldstow-trash" {
			t.Error("trash listed")
		}
	}
	m = admin.expect(admin.do("GET", "/api/search?source=demo&q=hello&hidden=1", ""), 200, "")
	if len(m["items"].([]any)) != 0 {
		t.Errorf("trash searchable: %v", m["items"])
	}
	m = admin.expect(admin.do("GET", "/api/search?source=demo&q=meta&hidden=1", ""), 200, "")
	if len(m["items"].([]any)) != 0 {
		t.Errorf("trash meta searchable: %v", m["items"])
	}
	rec := admin.do("GET", "/api/raw/demo", "")
	zr, _ := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	for _, f := range zr.File {
		if strings.Contains(f.Name, ".foldstow-trash") {
			t.Errorf("zip contains trash entry %q", f.Name)
		}
	}
	admin.expect(admin.do("POST", "/api/shares", `{"sourceId":"demo","path":".foldstow-trash/`+id+`/item"}`), 404, "not_found")

	// List.
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	items := m["items"].([]any)
	if len(items) != 1 || m["total"].(float64) != 20 {
		t.Fatalf("trash list = %v", m)
	}
	it := items[0].(map[string]any)
	if it["id"] != id || it["name"] != "hello.txt" || it["originalPath"] != "hello.txt" || it["isDir"] != false || it["size"].(float64) != 20 ||
		it["deletedBy"].(float64) != 1 || it["deletedByName"] != "admin" || it["deletedAt"] == nil {
		t.Errorf("trash item = %v", it)
	}

	// Restore to the original place.
	m = admin.expect(admin.do("POST", "/api/trash/demo/"+id+"/restore", ""), 200, "")
	if m["path"] != "hello.txt" || m["size"].(float64) != 20 {
		t.Errorf("restored = %v", m)
	}
	admin.expect(admin.do("POST", "/api/trash/demo/"+id+"/restore", ""), 404, "not_found")
	// Delete again, recreate a file in its place → restored with suffix.
	m = admin.expect(admin.do("DELETE", "/api/fs/demo/hello.txt", ""), 200, "")
	id2 := m["trashId"].(string)
	admin.expect(admin.do("PUT", "/api/fs/demo/hello.txt", "replacement"), 201, "")
	m = admin.expect(admin.do("POST", "/api/trash/demo/"+id2+"/restore", ""), 200, "")
	if m["path"] != "hello (restored).txt" {
		t.Errorf("suffix restore = %v", m["path"])
	}
	// Restore recreates missing parents: trash Users/bob/bob.txt, then
	// permanently delete Users/bob.
	m = admin.expect(admin.do("DELETE", "/api/fs/demo/Users/bob/bob.txt", ""), 200, "")
	id3 := m["trashId"].(string)
	admin.expect(admin.do("DELETE", "/api/fs/demo/Users/bob?permanent=1", ""), 204, "")
	m = admin.expect(admin.do("POST", "/api/trash/demo/"+id3+"/restore", ""), 200, "")
	if m["path"] != "Users/bob/bob.txt" {
		t.Errorf("parent-recreating restore = %v", m["path"])
	}
	// Folder delete carries a size; permanent delete of a trash item; bad ids.
	m = admin.expect(admin.do("DELETE", "/api/fs/demo/Users/bob", ""), 200, "")
	id4 := m["trashId"].(string)
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	if its := m["items"].([]any); len(its) != 1 || its[0].(map[string]any)["isDir"] != true || its[0].(map[string]any)["size"].(float64) != 3 {
		t.Errorf("folder trash item = %v", its)
	}
	admin.expect(admin.do("DELETE", "/api/trash/demo/"+id4, ""), 204, "")
	admin.expect(admin.do("DELETE", "/api/trash/demo/"+id4, ""), 404, "not_found")
	admin.expect(admin.do("DELETE", "/api/trash/demo/../../x", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/trash/nope", ""), 404, "unknown_source")
	// Read-only source and read token.
	admin.expect(admin.do("DELETE", "/api/fs/ro/r.txt", ""), 403, "read_only")
	admin.expect(admin.do("GET", "/api/trash/ro", ""), 200, "")
	admin.expect(admin.do("DELETE", "/api/trash/ro", ""), 403, "read_only")
	m = admin.expect(admin.do("POST", "/api/auth/tokens", `{"name":"r","scope":"read"}`), 201, "")
	rt := &client{env: e, bearer: m["secret"].(string)}
	rt.expect(rt.do("DELETE", "/api/fs/demo/hello.txt", ""), 403, "read_only")
	rt.expect(rt.do("DELETE", "/api/trash/demo", ""), 403, "read_only")
	// Root cannot be trashed; missing → 404.
	admin.expect(admin.do("DELETE", "/api/fs/demo/", ""), 403, "forbidden")
	admin.expect(admin.do("DELETE", "/api/fs/demo/nope", ""), 404, "not_found")

	// Scoped member: her deletions are presented relative to her grant.
	anna.expect(anna.do("PUT", "/api/fs/demo/sub/new.txt", "x"), 201, "")
	m = anna.expect(anna.do("DELETE", "/api/fs/demo/sub/new.txt", ""), 200, "")
	annaID := m["trashId"].(string)
	anna.expect(anna.do("DELETE", "/api/fs/demo/", ""), 403, "forbidden")
	m = admin.expect(admin.do("DELETE", "/api/fs/demo/hello.txt", ""), 200, "")
	adminID := m["trashId"].(string)
	m = anna.expect(anna.do("GET", "/api/trash/demo", ""), 200, "")
	its := m["items"].([]any)
	if len(its) != 1 || its[0].(map[string]any)["originalPath"] != "sub/new.txt" || its[0].(map[string]any)["deletedByName"] != "anna" {
		t.Errorf("anna trash = %v", its)
	}
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	seen := map[string]string{}
	for _, x := range m["items"].([]any) {
		xm := x.(map[string]any)
		seen[xm["id"].(string)] = xm["originalPath"].(string)
	}
	if seen[annaID] != "Users/anna/sub/new.txt" || seen[adminID] != "hello.txt" {
		t.Errorf("admin trash = %v", seen)
	}
	anna.expect(anna.do("POST", "/api/trash/demo/"+adminID+"/restore", ""), 404, "not_found")
	anna.expect(anna.do("DELETE", "/api/trash/demo/"+adminID, ""), 404, "not_found")
	m = anna.expect(anna.do("POST", "/api/trash/demo/"+annaID+"/restore", ""), 200, "")
	if m["path"] != "sub/new.txt" {
		t.Errorf("anna restore = %v", m["path"])
	}
	// Empty: anna's empty leaves admin's item; admin's empty clears all.
	anna.expect(anna.do("DELETE", "/api/fs/demo/sub/new.txt", ""), 200, "")
	anna.expect(anna.do("DELETE", "/api/trash/demo", ""), 204, "")
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	if its := m["items"].([]any); len(its) != 1 || its[0].(map[string]any)["id"] != adminID {
		t.Errorf("after anna's empty = %v", its)
	}
	admin.expect(admin.do("DELETE", "/api/trash/demo", ""), 204, "")
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	if len(m["items"].([]any)) != 0 || m["total"].(float64) != 0 {
		t.Errorf("after empty = %v", m)
	}

	// Retention: a backdated item is purged by the purger, a fresh one stays.
	baseSrc, _ := source.New("demo", "Demo", e.root, false)
	abs, _ := baseSrc.ResolveNoFollow("Users/anna/anna.txt")
	old, err := trash.Move(baseSrc, abs, "Users/anna/anna.txt", 1, time.Now().Add(-31*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	admin.expect(admin.do("DELETE", "/api/fs/demo/hello%20(restored).txt", ""), 200, "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		trash.RunPurger(ctx, []*source.Source{baseSrc}, 30*24*time.Hour, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	m = admin.expect(admin.do("GET", "/api/trash/demo", ""), 200, "")
	its = m["items"].([]any)
	if len(its) != 1 || its[0].(map[string]any)["id"] == old.ID {
		t.Errorf("after purge = %v", its)
	}
}

func TestTrashDisabled(t *testing.T) {
	e := newAuthEnvWith(t, false, false)
	admin := setupAdmin(e)
	admin.expect(admin.do("DELETE", "/api/fs/demo/hello.txt", ""), 204, "")
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-trash")); !os.IsNotExist(err) {
		t.Error("no trash folder should be created when disabled")
	}
	admin.expect(admin.do("GET", "/api/trash/demo", ""), 404, "not_found")
	admin.expect(admin.do("DELETE", "/api/trash/demo", ""), 404, "not_found")
	admin.expect(admin.do("POST", "/api/trash/demo/01ARZ3NDEKTSV4RRFFQ69G5FAV/restore", ""), 404, "not_found")
}

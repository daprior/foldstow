package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/preview"
	"github.com/daprior/foldstow/internal/source"
)

// authEnv is a handler with real local auth over a temp source tree:
//
//	demo/  hello.txt, Users/anna/{anna.txt, sub/}, Users/bob/bob.txt
//	ro/    r.txt (read-only source)
type authEnv struct {
	t     *testing.T
	h     http.Handler
	store *auth.Store
	root  string
}

type client struct {
	env    *authEnv
	cookie *http.Cookie
	bearer string
	csrf   bool
	peer   string // overrides the fake RemoteAddr
}

func newAuthEnv(t *testing.T) *authEnv {
	t.Helper()
	return newAuthEnvWith(t, false, false)
}

// newAuthEnvWith builds the env with the trash enabled and/or auth.mode none
// (store still present, as the server does it).
func newAuthEnvWith(t *testing.T, trashOn, modeNone bool) *authEnv {
	t.Helper()
	return newAuthEnvOpts(t, envOpts{trash: trashOn, none: modeNone})
}

type envOpts struct {
	trash          bool
	none           bool
	usage          func(*source.Source) source.Usage
	trustedProxies []string
	publicSetup    bool
	logger         *slog.Logger
}

// testPeer is the default fake client address: a private one, because
// first-run setup is restricted to private networks.
const testPeer = "192.168.0.10:5555"

func newAuthEnvOpts(t *testing.T, o envOpts) *authEnv {
	t.Helper()
	trashOn, modeNone := o.trash, o.none
	base := t.TempDir()
	root := filepath.Join(base, "demo")
	ro := filepath.Join(base, "ro")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "Users", "anna", "sub"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "Users", "bob"), 0o755))
	must(os.MkdirAll(ro, 0o755))
	must(os.WriteFile(filepath.Join(root, "hello.txt"), []byte("top secret top-level"), 0o644))
	must(os.WriteFile(filepath.Join(root, "Users", "anna", "anna.txt"), []byte("anna"), 0o644))
	must(os.WriteFile(filepath.Join(root, "Users", "bob", "bob.txt"), []byte("bob"), 0o644))
	must(os.WriteFile(filepath.Join(ro, "r.txt"), []byte("r"), 0o644))

	s1, err := source.New("demo", "Demo", root, false)
	must(err)
	s1.HasPreview = preview.Supported
	s2, err := source.New("ro", "Read Only", ro, true)
	must(err)
	store, err := auth.Open(filepath.Join(base, "foldstow.db"))
	must(err)
	t.Cleanup(func() { store.Close() })
	gen, err := preview.New(filepath.Join(base, "data"))
	must(err)
	a := &auth.Authenticator{Store: store, Mode: "local", SessionTTL: 30 * 24 * time.Hour}
	if modeNone {
		a = auth.None()
	}
	secret, err := auth.LoadOrCreateSecret(filepath.Join(base, "secret"))
	must(err)
	logger := o.logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	h := New(Deps{
		Sources:          []*source.Source{s1, s2},
		Preview:          gen,
		Version:          "test",
		Logger:           logger,
		Auth:             a,
		Store:            store,
		Secret:           secret,
		TrashEnabled:     trashOn,
		TrashDays:        30,
		Usage:            o.usage,
		TrustedProxies:   o.trustedProxies,
		AllowPublicSetup: o.publicSetup,
	})
	return &authEnv{t: t, h: h, store: store, root: root}
}

func (e *authEnv) anon() *client { return &client{env: e, csrf: true} }

// do performs a request; the client's cookie/bearer and (optionally) the
// CSRF header are attached. Set-Cookie responses update the client.
func (c *client) do(method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.RemoteAddr = testPeer
	if c.peer != "" {
		req.RemoteAddr = c.peer
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.csrf && c.bearer == "" {
		req.Header.Set(auth.ClientHeader, auth.ClientValue)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	c.env.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == auth.CookieName {
			if ck.MaxAge < 0 || ck.Value == "" {
				c.cookie = nil
			} else {
				c.cookie = &http.Cookie{Name: ck.Name, Value: ck.Value}
			}
		}
	}
	return rec
}

func (c *client) json(rec *httptest.ResponseRecorder) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		c.env.t.Fatalf("bad json (%d): %s", rec.Code, rec.Body.String())
	}
	return m
}

func (c *client) expect(rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	c.env.t.Helper()
	if rec.Code != status {
		c.env.t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	if code == "" || rec.Code == 204 {
		if rec.Code == 204 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			return nil
		}
		return c.json(rec)
	}
	m := c.json(rec)
	errObj, _ := m["error"].(map[string]any)
	if errObj["code"] != code {
		c.env.t.Fatalf("error code = %v, want %s (body=%s)", errObj["code"], code, rec.Body.String())
	}
	return m
}

func (c *client) login(user, pw string) *httptest.ResponseRecorder {
	return c.do("POST", "/api/auth/login", `{"username":"`+user+`","password":"`+pw+`"}`)
}

func TestSetupFlow(t *testing.T) {
	e := newAuthEnv(t)
	c := e.anon()

	// Fresh: status says setup required; protected endpoints are 401.
	m := c.expect(c.do("GET", "/api/auth/status", ""), 200, "")
	if m["mode"] != "local" || m["setupRequired"] != true || m["authenticated"] != false || m["user"] != nil || m["version"] != "test" {
		t.Errorf("fresh status = %v", m)
	}
	if tr, _ := m["trash"].(map[string]any); tr["enabled"] != false || tr["retentionDays"].(float64) != 30 {
		t.Errorf("status trash = %v", m["trash"])
	}
	c.expect(c.do("GET", "/api/sources", ""), 401, "unauthorized")
	c.expect(c.do("GET", "/api/fs/demo/", ""), 401, "unauthorized")
	c.expect(c.do("GET", "/api/raw/demo/hello.txt", ""), 401, "unauthorized")
	c.expect(c.do("GET", "/api/auth/me", ""), 401, "unauthorized")
	c.expect(c.do("GET", "/api/admin/users", ""), 401, "unauthorized")
	c.login("nobody", "whatever1")
	c.expect(c.login("nobody", "whatever1"), 401, "invalid_credentials")

	// Validation on setup.
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"A","password":"admin1234"}`), 400, "bad_request")
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"short"}`), 400, "bad_request")
	c.expect(c.do("POST", "/api/auth/setup", `nope`), 400, "bad_request")

	// Setup creates the admin and logs in via cookie.
	rec := c.do("POST", "/api/auth/setup", `{"username":"Admin","password":"admin1234","displayName":"The Admin"}`)
	m = c.expect(rec, 201, "")
	if m["username"] != "admin" || m["role"] != "admin" || m["displayName"] != "The Admin" || m["id"].(float64) != 1 {
		t.Errorf("setup user = %v", m)
	}
	if _, has := m["grants"]; !has {
		t.Error("user shape must include grants")
	}
	ck := rec.Result().Cookies()
	if len(ck) != 1 || ck[0].Name != auth.CookieName || !ck[0].HttpOnly || ck[0].SameSite != http.SameSiteLaxMode || ck[0].Secure || ck[0].Path != "/" || ck[0].MaxAge != 30*24*3600 {
		t.Errorf("cookie = %+v", ck)
	}
	if c.cookie == nil {
		t.Fatal("client did not capture cookie")
	}

	// Setup only once.
	c.expect(e.anon().do("POST", "/api/auth/setup", `{"username":"evil","password":"evilevil1"}`), 409, "already_setup")
	m = c.expect(c.do("GET", "/api/auth/status", ""), 200, "")
	if m["setupRequired"] != false || m["authenticated"] != true || m["user"].(map[string]any)["username"] != "admin" {
		t.Errorf("status after setup = %v", m)
	}

	// Authenticated admin sees everything.
	m = c.expect(c.do("GET", "/api/auth/me", ""), 200, "")
	if m["username"] != "admin" {
		t.Errorf("me = %v", m)
	}
	m = c.expect(c.do("GET", "/api/sources", ""), 200, "")
	srcs := m["sources"].([]any)
	if len(srcs) != 2 || srcs[0].(map[string]any)["readOnly"] != false || srcs[1].(map[string]any)["readOnly"] != true {
		t.Errorf("admin sources = %v", srcs)
	}
	c.expect(c.do("GET", "/api/fs/demo/Users/anna/anna.txt", ""), 200, "")

	// Login with wrong password / case-insensitive username.
	c2 := e.anon()
	c2.expect(c2.login("ADMIN", "wrong-pass"), 401, "invalid_credentials")
	m = c2.expect(c2.login("ADMIN", "admin1234"), 200, "")
	if m["lastLoginAt"] == nil {
		t.Error("lastLoginAt should be set after login")
	}

	// Logout clears cookie and invalidates the session.
	saved := *c2.cookie
	rec = c2.do("POST", "/api/auth/logout", "")
	c2.expect(rec, 204, "")
	if c2.cookie != nil {
		t.Error("logout should clear the cookie")
	}
	c2.cookie = &saved
	c2.expect(c2.do("GET", "/api/auth/me", ""), 401, "unauthorized")
	// Invalid cookie is cleared by the server.
	c3 := e.anon()
	c3.cookie = &http.Cookie{Name: auth.CookieName, Value: "garbage"}
	rec = c3.do("GET", "/api/auth/status", "")
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("stale cookie should be cleared: %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestCSRF(t *testing.T) {
	e := newAuthEnv(t)
	c := e.anon()
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")

	// Cookie session without the header: mutations rejected, reads fine.
	c.csrf = false
	c.expect(c.do("GET", "/api/fs/demo/", ""), 200, "")
	c.expect(c.do("PUT", "/api/fs/demo/new.txt", "data"), 403, "csrf")
	c.expect(c.do("POST", "/api/fs/demo/dir", `{"type":"dir"}`), 403, "csrf")
	c.expect(c.do("DELETE", "/api/fs/demo/hello.txt", ""), 403, "csrf")
	c.expect(c.do("POST", "/api/auth/logout", ""), 403, "csrf")
	c.expect(c.do("POST", "/api/auth/tokens", `{"name":"x","scope":"read"}`), 403, "csrf")
	c.expect(c.do("PATCH", "/api/admin/users/1", `{"displayName":"x"}`), 403, "csrf")
	if _, err := os.Stat(filepath.Join(e.root, "hello.txt")); err != nil {
		t.Fatal("hello.txt must still exist")
	}
	// Wrong header value is also rejected.
	c.expect(c.do("PUT", "/api/fs/demo/new.txt", "data", auth.ClientHeader, "curl"), 403, "csrf")
	// With the header everything works.
	c.csrf = true
	c.expect(c.do("PUT", "/api/fs/demo/new.txt", "data"), 201, "")
}

func TestTokensAndScopes(t *testing.T) {
	e := newAuthEnv(t)
	c := e.anon()
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")

	// Create a read token.
	m := c.expect(c.do("POST", "/api/auth/tokens", `{"name":"backup script","scope":"read"}`), 201, "")
	secret := m["secret"].(string)
	tok := m["token"].(map[string]any)
	if !strings.HasPrefix(secret, "foldstow_") || tok["prefix"] != secret[:13] || tok["scope"] != "read" || tok["expiresAt"] != nil || tok["lastUsedAt"] != nil {
		t.Errorf("token = %v secret=%s", tok, secret)
	}
	if _, has := m["token"].(map[string]any)["secret"]; has {
		t.Error("secret must not be inside the token object")
	}
	m = c.expect(c.do("GET", "/api/auth/tokens", ""), 200, "")
	if list := m["tokens"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "backup script" {
		t.Errorf("tokens = %v", m)
	}
	// Validation.
	c.expect(c.do("POST", "/api/auth/tokens", `{"name":"","scope":"read"}`), 400, "bad_request")
	c.expect(c.do("POST", "/api/auth/tokens", `{"name":"x","scope":"root"}`), 400, "bad_request")
	c.expect(c.do("POST", "/api/auth/tokens", `{"name":"x","scope":"read","expiresAt":"tomorrow"}`), 400, "bad_request")
	c.expect(c.do("POST", "/api/auth/tokens", `{"name":"x","scope":"read","expiresAt":"2000-01-01T00:00:00Z"}`), 400, "bad_request")
	m = c.expect(c.do("POST", "/api/auth/tokens", `{"name":"writer","scope":"write","expiresAt":"2999-01-01T00:00:00Z"}`), 201, "")
	writeSecret := m["secret"].(string)
	if m["token"].(map[string]any)["expiresAt"] == nil {
		t.Error("expiresAt should be set")
	}

	// Bearer with read scope: reads OK (no CSRF header needed), writes 403.
	rt := &client{env: e, bearer: secret}
	rt.expect(rt.do("GET", "/api/auth/me", ""), 200, "")
	m = rt.expect(rt.do("GET", "/api/sources", ""), 200, "")
	if m["sources"].([]any)[0].(map[string]any)["readOnly"] != true {
		t.Error("read token must present sources as read-only")
	}
	rt.expect(rt.do("GET", "/api/fs/demo/hello.txt", ""), 200, "")
	rt.expect(rt.do("GET", "/api/raw/demo/hello.txt", ""), 200, "")
	rt.expect(rt.do("PUT", "/api/fs/demo/x.txt", "x"), 403, "read_only")
	rt.expect(rt.do("DELETE", "/api/fs/demo/hello.txt", ""), 403, "read_only")
	rt.expect(rt.do("PATCH", "/api/fs/demo/hello.txt", `{"action":"rename","destination":"y.txt"}`), 403, "read_only")
	// Read token cannot mutate admin resources either.
	rt.expect(rt.do("POST", "/api/admin/users", `{"username":"x","password":"xxxxxxxx"}`), 403, "forbidden")
	rt.expect(rt.do("GET", "/api/admin/users", ""), 200, "")
	// Tokens cannot manage tokens or the account.
	rt.expect(rt.do("GET", "/api/auth/tokens", ""), 403, "forbidden")
	rt.expect(rt.do("PATCH", "/api/auth/me", `{"displayName":"x"}`), 403, "forbidden")
	rt.expect(rt.do("POST", "/api/auth/logout", ""), 403, "forbidden")
	// lastUsedAt now set.
	m = c.expect(c.do("GET", "/api/auth/tokens", ""), 200, "")
	if m["tokens"].([]any)[0].(map[string]any)["lastUsedAt"] == nil {
		t.Error("lastUsedAt should be tracked")
	}

	// Write token can write without CSRF header.
	wt := &client{env: e, bearer: writeSecret}
	wt.expect(wt.do("PUT", "/api/fs/demo/x.txt", "x"), 201, "")
	// Admin mutations need a browser session even with a write token (S8).
	wt.expect(wt.do("POST", "/api/admin/users", `{"username":"viatoken","password":"viatoken1"}`), 403, "forbidden")
	wt.expect(wt.do("GET", "/api/admin/users", ""), 200, "")

	// Bad / unknown tokens are 401.
	bad := &client{env: e, bearer: "foldstow_doesnotexist"}
	bad.expect(bad.do("GET", "/api/auth/me", ""), 401, "unauthorized")

	// Delete token: then it stops working.
	id := int(tok["id"].(float64))
	c.expect(c.do("DELETE", "/api/auth/tokens/"+itoa(id), ""), 204, "")
	c.expect(c.do("DELETE", "/api/auth/tokens/"+itoa(id), ""), 404, "not_found")
	c.expect(c.do("DELETE", "/api/auth/tokens/abc", ""), 404, "not_found")
	rt.expect(rt.do("GET", "/api/auth/me", ""), 401, "unauthorized")

	// A user with only read grants cannot mint a write token.
	c.expect(c.do("POST", "/api/admin/users", `{"username":"reader","password":"reader123","grants":[{"sourceId":"demo","level":"read","path":""}]}`), 201, "")
	r := e.anon()
	r.expect(r.login("reader", "reader123"), 200, "")
	r.expect(r.do("POST", "/api/auth/tokens", `{"name":"w","scope":"write"}`), 400, "bad_request")
	r.expect(r.do("POST", "/api/auth/tokens", `{"name":"r","scope":"read"}`), 201, "")
}

func itoa(i int) string    { return strings.TrimSpace(strings.Repeat(" ", 0) + jsonNum(i)) }
func jsonNum(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestScopedUser(t *testing.T) {
	e := newAuthEnv(t)
	admin := e.anon()
	admin.expect(admin.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")

	// Grant validation: unknown source, bad path.
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"anna","password":"annapass1","grants":[{"sourceId":"nope","level":"read"}]}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"anna","password":"annapass1","grants":[{"sourceId":"demo","level":"read","path":"../x"}]}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"anna","password":"annapass1","grants":[{"sourceId":"demo","level":"admin"}]}`), 400, "bad_request")

	// Anna: write in demo scoped to Users/anna, nothing in ro.
	m := admin.expect(admin.do("POST", "/api/admin/users",
		`{"username":"Anna","password":"annapass1","displayName":"Anna","grants":[{"sourceId":"demo","level":"write","path":"Users/anna/"}]}`), 201, "")
	if m["username"] != "anna" || m["role"] != "user" {
		t.Errorf("anna = %v", m)
	}
	if g := m["grants"].([]any)[0].(map[string]any); g["path"] != "Users/anna" || g["level"] != "write" {
		t.Errorf("anna grants = %v", m["grants"])
	}
	// Duplicate username.
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"anna","password":"annapass1"}`), 409, "conflict")

	anna := e.anon()
	anna.expect(anna.login("anna", "annapass1"), 200, "")
	// Only her source, writable.
	m = anna.expect(anna.do("GET", "/api/sources", ""), 200, "")
	srcs := m["sources"].([]any)
	if len(srcs) != 1 || srcs[0].(map[string]any)["id"] != "demo" || srcs[0].(map[string]any)["readOnly"] != false {
		t.Errorf("anna sources = %v", srcs)
	}
	// Root of "demo" is Users/anna for her.
	m = anna.expect(anna.do("GET", "/api/fs/demo", ""), 200, "")
	if m["path"] != "" || m["name"] != "Demo" {
		t.Errorf("scoped root = %v", m)
	}
	names := map[string]bool{}
	for _, it := range m["items"].([]any) {
		im := it.(map[string]any)
		names[im["name"].(string)] = true
		if strings.Contains(im["path"].(string), "Users/") {
			t.Errorf("scoped paths must be relative to the grant root: %v", im["path"])
		}
	}
	if !names["anna.txt"] || !names["sub"] || len(names) != 2 {
		t.Errorf("scoped listing = %v", names)
	}
	anna.expect(anna.do("GET", "/api/fs/demo/anna.txt", ""), 200, "")
	anna.expect(anna.do("GET", "/api/raw/demo/anna.txt", ""), 200, "")
	// Nothing above her folder is reachable.
	anna.expect(anna.do("GET", "/api/fs/demo/../bob/bob.txt", ""), 400, "invalid_path")
	anna.expect(anna.do("GET", "/api/fs/demo/..%2Fbob%2Fbob.txt", ""), 400, "invalid_path")
	anna.expect(anna.do("GET", "/api/fs/demo/hello.txt", ""), 404, "not_found")
	anna.expect(anna.do("GET", "/api/fs/demo/Users/bob/bob.txt", ""), 404, "not_found")
	anna.expect(anna.do("GET", "/api/fs/ro/", ""), 404, "unknown_source")
	anna.expect(anna.do("GET", "/api/usage/ro", ""), 404, "unknown_source")
	anna.expect(anna.do("GET", "/api/search?source=ro&q=r", ""), 404, "unknown_source")
	m = anna.expect(anna.do("GET", "/api/search?source=demo&q=.txt", ""), 200, "")
	if items := m["items"].([]any); len(items) != 1 || items[0].(map[string]any)["path"] != "anna.txt" {
		t.Errorf("scoped search = %v", items)
	}
	// Writes land inside her folder; the root she sees cannot be deleted.
	anna.expect(anna.do("PUT", "/api/fs/demo/sub/new.txt", "hi"), 201, "")
	if _, err := os.Stat(filepath.Join(e.root, "Users", "anna", "sub", "new.txt")); err != nil {
		t.Error("upload did not land in Users/anna/sub")
	}
	anna.expect(anna.do("DELETE", "/api/fs/demo/", ""), 403, "forbidden")
	anna.expect(anna.do("PATCH", "/api/fs/demo/anna.txt", `{"action":"move","destination":"../escape.txt"}`), 400, "invalid_path")
	anna.expect(anna.do("GET", "/api/raw/demo", ""), 200, "")
	// Admin endpoints are off limits.
	anna.expect(anna.do("GET", "/api/admin/users", ""), 403, "forbidden")
	anna.expect(anna.do("GET", "/api/admin/sources", ""), 403, "forbidden")

	// Admin downgrades her to read on the whole source + read on ro.
	admin.expect(admin.do("PATCH", "/api/admin/users/2",
		`{"grants":[{"sourceId":"demo","level":"read","path":""},{"sourceId":"ro","level":"write","path":""}]}`), 200, "")
	m = anna.expect(anna.do("GET", "/api/sources", ""), 200, "")
	srcs = m["sources"].([]any)
	if len(srcs) != 2 || srcs[0].(map[string]any)["readOnly"] != true || srcs[1].(map[string]any)["readOnly"] != true {
		t.Errorf("sources after regrant = %v (ro source stays read-only even with a write grant)", srcs)
	}
	anna.expect(anna.do("GET", "/api/fs/demo/hello.txt", ""), 200, "")
	anna.expect(anna.do("PUT", "/api/fs/demo/nope.txt", "x"), 403, "read_only")
	anna.expect(anna.do("PUT", "/api/fs/ro/nope.txt", "x"), 403, "read_only")

	// A grant path that does not exist yet is created when the source is writable.
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[{"sourceId":"demo","level":"write","path":"Users/anna-new"}]}`), 200, "")
	if fi, err := os.Stat(filepath.Join(e.root, "Users", "anna-new")); err != nil || !fi.IsDir() {
		t.Error("grant folder should have been created")
	}
	m = anna.expect(anna.do("GET", "/api/fs/demo", ""), 200, "")
	if len(m["items"].([]any)) != 0 {
		t.Errorf("new scoped root should be empty: %v", m["items"])
	}

	// Disabled user: existing session dies, login fails.
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"disabled":true}`), 200, "")
	anna.expect(anna.do("GET", "/api/auth/me", ""), 401, "unauthorized")
	anna.expect(anna.login("anna", "annapass1"), 401, "invalid_credentials")
}

func TestAdminUsersAndLastAdmin(t *testing.T) {
	e := newAuthEnv(t)
	admin := e.anon()
	admin.expect(admin.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")

	m := admin.expect(admin.do("GET", "/api/admin/sources", ""), 200, "")
	if len(m["sources"].([]any)) != 2 {
		t.Errorf("admin sources = %v", m)
	}
	m = admin.expect(admin.do("GET", "/api/admin/users", ""), 200, "")
	if len(m["users"].([]any)) != 1 {
		t.Errorf("users = %v", m)
	}
	admin.expect(admin.do("GET", "/api/admin/users/1", ""), 200, "")
	admin.expect(admin.do("GET", "/api/admin/users/99", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/admin/users/abc", ""), 404, "not_found")

	// Last admin protection.
	admin.expect(admin.do("PATCH", "/api/admin/users/1", `{"role":"user"}`), 400, "last_admin")
	admin.expect(admin.do("PATCH", "/api/admin/users/1", `{"disabled":true}`), 400, "last_admin")
	admin.expect(admin.do("DELETE", "/api/admin/users/1", ""), 400, "last_admin")

	// Second admin; now self-delete is still refused but demotion works.
	m = admin.expect(admin.do("POST", "/api/admin/users", `{"username":"boss","password":"bosspass1","role":"admin","grants":[{"sourceId":"demo","level":"read"}]}`), 201, "")
	if len(m["grants"].([]any)) != 0 {
		t.Error("admins should not keep explicit grants")
	}
	admin.expect(admin.do("DELETE", "/api/admin/users/1", ""), 400, "last_admin")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"displayName":"Big Boss","password":"newbosspw1"}`), 200, "")
	boss := e.anon()
	boss.expect(boss.login("boss", "bosspass1"), 401, "invalid_credentials")
	boss.expect(boss.login("boss", "newbosspw1"), 200, "")
	boss.expect(boss.do("DELETE", "/api/admin/users/1", ""), 204, "")
	boss.expect(boss.do("DELETE", "/api/admin/users/2", ""), 400, "last_admin")
	admin.expect(admin.do("GET", "/api/auth/me", ""), 401, "unauthorized")

	// Self-service profile: display name, password with currentPassword.
	boss.expect(boss.do("PATCH", "/api/auth/me", `{}`), 400, "bad_request")
	boss.expect(boss.do("PATCH", "/api/auth/me", `{"password":"anothernew1"}`), 403, "wrong_password")
	boss.expect(boss.do("PATCH", "/api/auth/me", `{"password":"anothernew1","currentPassword":"wrong"}`), 403, "wrong_password")
	boss.expect(boss.do("PATCH", "/api/auth/me", `{"password":"short","currentPassword":"newbosspw1"}`), 400, "bad_request")
	m = boss.expect(boss.do("PATCH", "/api/auth/me", `{"displayName":"B","password":"anothernew1","currentPassword":"newbosspw1"}`), 200, "")
	if m["displayName"] != "B" {
		t.Errorf("me after patch = %v", m)
	}
	// Current session survives a password change; a second one does not.
	other := e.anon()
	other.expect(other.login("boss", "anothernew1"), 200, "")
	boss.expect(boss.do("PATCH", "/api/auth/me", `{"password":"yetanother1","currentPassword":"anothernew1"}`), 200, "")
	boss.expect(boss.do("GET", "/api/auth/me", ""), 200, "")
	other.expect(other.do("GET", "/api/auth/me", ""), 401, "unauthorized")
}

func TestRateLimit(t *testing.T) {
	e := newAuthEnv(t)
	c := e.anon()
	c.expect(c.do("POST", "/api/auth/setup", `{"username":"admin","password":"admin1234"}`), 201, "")
	// Only failures count: 10 wrong passwords for "admin" from this IP, then
	// even the right one is refused for a minute (setup did not count).
	for i := 0; i < 10; i++ {
		c.expect(c.login("admin", "wrong"), 401, "invalid_credentials")
	}
	rec := c.login("admin", "admin1234")
	c.expect(rec, 429, "rate_limited")
	if rec.Header().Get("Retry-After") != "60" {
		t.Error("missing Retry-After")
	}
	// Other IPs are unaffected.
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"username":"admin","password":"admin1234"}`))
	req.RemoteAddr = "198.51.100.7:1"
	req.Header.Set(auth.ClientHeader, auth.ClientValue)
	rec = httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("other ip: %d", rec.Code)
	}
}

func TestModeNone(t *testing.T) {
	e := newEnv(t) // Deps.Auth == nil → mode none
	rec := e.do("GET", "/api/auth/status", nil)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	m := e.json(rec)
	u, _ := m["user"].(map[string]any)
	if m["mode"] != "none" || m["setupRequired"] != false || m["authenticated"] != true || u["id"].(float64) != 0 || u["username"] != "anonymous" || u["role"] != "admin" {
		t.Errorf("mode none status = %v", m)
	}
	// Full access, no CSRF header, no login.
	if rec := e.do("PUT", "/api/fs/demo/none.txt", strings.NewReader("x")); rec.Code != 201 {
		t.Errorf("write in mode none: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do("GET", "/api/auth/me", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "anonymous") {
		t.Errorf("me in mode none: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/logout", nil); rec.Code != 204 {
		t.Errorf("logout in mode none: %d", rec.Code)
	}
	e.expectError(e.do("POST", "/api/auth/login", strings.NewReader(`{"username":"a","password":"b"}`)), 400, "bad_request")
	e.expectError(e.do("POST", "/api/auth/setup", strings.NewReader(`{"username":"admin","password":"admin1234"}`)), 400, "bad_request")
	e.expectError(e.do("GET", "/api/auth/tokens", nil), 400, "bad_request")
	e.expectError(e.do("GET", "/api/admin/users", nil), 400, "bad_request")
	if rec := e.do("GET", "/api/admin/sources", nil); rec.Code != 200 {
		t.Errorf("admin sources in mode none: %d", rec.Code)
	}
}

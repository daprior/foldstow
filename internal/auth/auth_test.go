package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "foldstow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(h, "correct horse") || VerifyPassword(h, "wrong") || VerifyPassword("garbage", "x") {
		t.Error("verify mismatch")
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Error("salts must differ")
	}
	for in, want := range map[string]string{"Anna": "anna", " bob.smith_1-x ": "bob.smith_1-x"} {
		if got, err := NormalizeUsername(in); err != nil || got != want {
			t.Errorf("NormalizeUsername(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"a", "has space", "ÆØÅ", "x/y", string(make([]byte, 33))} {
		if _, err := NormalizeUsername(bad); err == nil {
			t.Errorf("NormalizeUsername(%q) should fail", bad)
		}
	}
	if ValidatePassword("short") == nil || ValidatePassword(string(make([]rune, 129))) == nil || ValidatePassword("12345678") != nil {
		t.Error("password length rules wrong")
	}
}

func TestMigrateIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "foldstow.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(context.Background(), NewUser{Username: "a", Password: "password1"}); err == nil {
		t.Error("username 'a' too short should fail")
	}
	if _, err := s.CreateUser(context.Background(), NewUser{Username: "ab", Password: "password1"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(p) // reopen: schema already present, data kept
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n, _ := s.CountUsers(context.Background()); n != 1 {
		t.Errorf("users after reopen = %d", n)
	}
}

func TestUsersCRUDAndGrants(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	setup, _ := s.SetupRequired(ctx)
	if !setup {
		t.Fatal("fresh db should require setup")
	}
	admin, err := s.CreateFirstAdmin(ctx, NewUser{Username: "Admin", Password: "admin1234", DisplayName: "  "})
	if err != nil {
		t.Fatal(err)
	}
	if admin.Username != "admin" || admin.DisplayName != "admin" || admin.Role != RoleAdmin || len(admin.Grants) != 0 {
		t.Errorf("admin = %+v", admin)
	}
	if _, err := s.CreateFirstAdmin(ctx, NewUser{Username: "other", Password: "admin1234"}); !errors.Is(err, ErrAlreadySetup) {
		t.Errorf("second setup: want ErrAlreadySetup, got %v", err)
	}
	if setup, _ = s.SetupRequired(ctx); setup {
		t.Error("setup should be done")
	}

	anna, err := s.CreateUser(ctx, NewUser{Username: "anna", Password: "annapass1", DisplayName: "Anna",
		Grants: []Grant{{SourceID: "filer", Level: LevelWrite, Path: "Users/anna"}, {SourceID: "photos", Level: LevelRead}}})
	if err != nil {
		t.Fatal(err)
	}
	if anna.Role != RoleUser || len(anna.Grants) != 2 || anna.Grants[0].SourceID != "filer" || anna.Grants[0].Path != "Users/anna" {
		t.Errorf("anna = %+v", anna)
	}
	if g, ok := anna.GrantFor("photos"); !ok || g.Level != LevelRead {
		t.Error("GrantFor photos")
	}
	if !anna.CanWriteSomething() {
		t.Error("anna has a write grant")
	}
	if _, err := s.CreateUser(ctx, NewUser{Username: "ANNA", Password: "whatever1"}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate: want ErrConflict, got %v", err)
	}
	if _, err := s.CreateUser(ctx, NewUser{Username: "bad", Password: "whatever1", Grants: []Grant{{SourceID: "x", Level: "admin"}}}); !errors.Is(err, ErrBadInput) {
		t.Errorf("bad grant level: %v", err)
	}
	if _, err := s.CreateUser(ctx, NewUser{Username: "bad", Password: "whatever1", Grants: []Grant{{SourceID: "x", Level: "read"}, {SourceID: "x", Level: "read"}}}); !errors.Is(err, ErrBadInput) {
		t.Errorf("duplicate grant: %v", err)
	}
	// Admin-role users get their grants dropped.
	boss, _ := s.CreateUser(ctx, NewUser{Username: "boss", Password: "bosspass1", Role: RoleAdmin, Grants: []Grant{{SourceID: "filer", Level: LevelRead}}})
	if len(boss.Grants) != 0 {
		t.Error("admin grants should be dropped")
	}

	users, _ := s.ListUsers(ctx)
	if len(users) != 3 || users[0].Username != "admin" || users[1].Username != "anna" {
		t.Errorf("list = %v", users)
	}
	got, err := s.GetUserByUsername(ctx, "Anna")
	if err != nil || got.ID != anna.ID {
		t.Errorf("GetUserByUsername: %v %v", got, err)
	}
	if _, err := s.GetUser(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing user: %v", err)
	}

	// Update: display name, grants, password.
	name := "Anna B"
	grants := []Grant{{SourceID: "filer", Level: LevelRead, Path: ""}}
	pw := "newpass123"
	up, err := s.UpdateUser(ctx, anna.ID, UserUpdate{DisplayName: &name, Grants: &grants, Password: &pw}, "")
	if err != nil {
		t.Fatal(err)
	}
	if up.DisplayName != "Anna B" || len(up.Grants) != 1 || up.Grants[0].Level != LevelRead {
		t.Errorf("updated = %+v", up)
	}
	if _, err := s.Authenticate(ctx, "anna", "annapass1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("old password should fail")
	}
	if u, err := s.Authenticate(ctx, "ANNA ", "newpass123"); err != nil || u.LastLoginAt == nil {
		t.Errorf("new password: %v %v", u, err)
	}
	empty := " "
	if _, err := s.UpdateUser(ctx, anna.ID, UserUpdate{DisplayName: &empty}, ""); !errors.Is(err, ErrBadInput) {
		t.Error("empty display name should fail")
	}

	// Disabled users cannot authenticate.
	dis := true
	if _, err := s.UpdateUser(ctx, anna.ID, UserUpdate{Disabled: &dis}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, "anna", "newpass123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("disabled user should not authenticate")
	}
	if _, err := s.Authenticate(ctx, "nobody", "newpass123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("unknown user should be invalid credentials")
	}

	// Delete cascades.
	if err := s.DeleteUser(ctx, anna.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUser(ctx, anna.ID); !errors.Is(err, ErrNotFound) {
		t.Error("anna should be gone")
	}
	if err := s.DeleteUser(ctx, 12345); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete missing: %v", err)
	}
}

// S8: an admin password reset revokes the user's API tokens; an own
// password change (RevokeTokens false) keeps them.
func TestPasswordResetRevokesTokens(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})
	_, secret, _ := s.CreateToken(ctx, u.ID, "t", LevelRead, nil)
	pw := "changed123"
	if _, err := s.UpdateUser(ctx, u.ID, UserUpdate{Password: &pw}, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LookupToken(ctx, secret); err != nil {
		t.Error("own password change should keep tokens")
	}
	pw2 := "reset12345"
	if _, err := s.UpdateUser(ctx, u.ID, UserUpdate{Password: &pw2, RevokeTokens: true}, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LookupToken(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Error("admin reset must revoke tokens")
	}
}

func TestLastAdminProtection(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	admin, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})
	user := RoleUser
	if _, err := s.UpdateUser(ctx, admin.ID, UserUpdate{Role: &user}, ""); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("demote last admin: %v", err)
	}
	dis := true
	if _, err := s.UpdateUser(ctx, admin.ID, UserUpdate{Disabled: &dis}, ""); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("disable last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("delete last admin: %v", err)
	}
	// With a second admin everything is allowed again.
	second, _ := s.CreateUser(ctx, NewUser{Username: "second", Password: "second123", Role: RoleAdmin})
	if _, err := s.UpdateUser(ctx, admin.ID, UserUpdate{Role: &user}, ""); err != nil {
		t.Errorf("demote with another admin present: %v", err)
	}
	// Now "second" is the last admin.
	if err := s.DeleteUser(ctx, second.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("delete new last admin: %v", err)
	}
	// A disabled admin does not count.
	third, _ := s.CreateUser(ctx, NewUser{Username: "third", Password: "third1234", Role: RoleAdmin})
	s.UpdateUser(ctx, third.ID, UserUpdate{Disabled: &dis}, "")
	if err := s.DeleteUser(ctx, second.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("disabled admins must not count: %v", err)
	}
}

func TestSessions(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	s.RenewAfter = time.Hour
	ttl := 30 * 24 * time.Hour

	u, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})
	secret, err := s.CreateSession(ctx, u.ID, ttl, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) < 40 {
		t.Errorf("secret too short: %d", len(secret))
	}
	got, sess, renewed, err := s.LookupSession(ctx, secret, ttl)
	if err != nil || got.ID != u.ID || renewed {
		t.Fatalf("lookup: %v %v renewed=%v", got, err, renewed)
	}
	if !sess.ExpiresAt.Equal(now.Add(ttl)) {
		t.Errorf("expires = %v", sess.ExpiresAt)
	}
	if _, _, _, err := s.LookupSession(ctx, "bogus", ttl); !errors.Is(err, ErrNotFound) {
		t.Error("bogus secret should be not found")
	}

	// Within RenewAfter: no renewal. After it: expiry slides.
	now = now.Add(30 * time.Minute)
	if _, _, renewed, _ = s.LookupSession(ctx, secret, ttl); renewed {
		t.Error("should not renew within an hour")
	}
	now = now.Add(31 * time.Minute)
	_, sess, renewed, _ = s.LookupSession(ctx, secret, ttl)
	if !renewed || !sess.ExpiresAt.Equal(now.Add(ttl)) {
		t.Errorf("should renew: renewed=%v expires=%v want %v", renewed, sess.ExpiresAt, now.Add(ttl))
	}

	// Sliding keeps it alive past the original 30 days.
	for i := 0; i < 40; i++ {
		now = now.Add(24 * time.Hour)
		if _, _, _, err := s.LookupSession(ctx, secret, ttl); err != nil {
			t.Fatalf("day %d: session died despite activity: %v", i, err)
		}
	}
	// Idle for 31 days: expired and deleted.
	now = now.Add(31 * 24 * time.Hour)
	if _, _, _, err := s.LookupSession(ctx, secret, ttl); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired session: want ErrNotFound, got %v", err)
	}

	// Logout.
	secret2, _ := s.CreateSession(ctx, u.ID, ttl, "", "")
	if err := s.DeleteSession(ctx, secret2); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.LookupSession(ctx, secret2, ttl); !errors.Is(err, ErrNotFound) {
		t.Error("deleted session should be gone")
	}

	// Password change keeps the current session, drops the others.
	keep, _ := s.CreateSession(ctx, u.ID, ttl, "", "")
	other, _ := s.CreateSession(ctx, u.ID, ttl, "", "")
	pw := "changed123"
	if _, err := s.UpdateUser(ctx, u.ID, UserUpdate{Password: &pw}, HashSecret(keep)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.LookupSession(ctx, keep, ttl); err != nil {
		t.Error("current session should survive password change")
	}
	if _, _, _, err := s.LookupSession(ctx, other, ttl); !errors.Is(err, ErrNotFound) {
		t.Error("other sessions should be dropped on password change")
	}

	// Disabled user: session invalid.
	second, _ := s.CreateUser(ctx, NewUser{Username: "second", Password: "second123"})
	ss, _ := s.CreateSession(ctx, second.ID, ttl, "", "")
	dis := true
	s.UpdateUser(ctx, second.ID, UserUpdate{Disabled: &dis}, "")
	if _, _, _, err := s.LookupSession(ctx, ss, ttl); !errors.Is(err, ErrNotFound) {
		t.Error("disabled user's session should be invalid")
	}
	if err := s.PurgeExpired(ctx); err != nil {
		t.Error(err)
	}
}

func TestTokens(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	u, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})

	exp := now.Add(time.Hour)
	tok, secret, err := s.CreateToken(ctx, u.ID, "backup", LevelRead, &exp)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Prefix != secret[:len(TokenPrefix)+4] || tok.Prefix[:len(TokenPrefix)] != TokenPrefix || tok.Scope != LevelRead || tok.ExpiresAt == nil || tok.LastUsedAt != nil {
		t.Errorf("token = %+v secret=%s", tok, secret)
	}
	gotU, gotT, err := s.LookupToken(ctx, secret)
	if err != nil || gotU.ID != u.ID || gotT.ID != tok.ID || gotT.LastUsedAt == nil {
		t.Fatalf("lookup: %v %v %v", gotU, gotT, err)
	}
	if _, _, err := s.LookupToken(ctx, "foldstow_nope"); !errors.Is(err, ErrNotFound) {
		t.Error("unknown token")
	}
	if _, _, err := s.LookupToken(ctx, "not-a-token"); !errors.Is(err, ErrNotFound) {
		t.Error("wrong prefix")
	}
	list, _ := s.ListTokens(ctx, u.ID)
	if len(list) != 1 || list[0].ID != tok.ID {
		t.Errorf("list = %v", list)
	}
	// Expiry.
	now = now.Add(2 * time.Hour)
	if _, _, err := s.LookupToken(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Error("expired token should be rejected")
	}
	// Validation.
	past := now.Add(-time.Minute)
	if _, _, err := s.CreateToken(ctx, u.ID, "x", LevelRead, &past); !errors.Is(err, ErrBadInput) {
		t.Error("past expiry should fail")
	}
	if _, _, err := s.CreateToken(ctx, u.ID, "", LevelRead, nil); !errors.Is(err, ErrBadInput) {
		t.Error("empty name should fail")
	}
	if _, _, err := s.CreateToken(ctx, u.ID, "x", "admin", nil); !errors.Is(err, ErrBadInput) {
		t.Error("bad scope should fail")
	}
	// Ownership on delete.
	other, _ := s.CreateUser(ctx, NewUser{Username: "other", Password: "other1234"})
	if err := s.DeleteToken(ctx, other.ID, tok.ID); !errors.Is(err, ErrNotFound) {
		t.Error("other user must not delete my token")
	}
	if err := s.DeleteToken(ctx, u.ID, tok.ID); err != nil {
		t.Error(err)
	}
	// Deleting a user removes their tokens.
	_, sec2, _ := s.CreateToken(ctx, other.ID, "t", LevelWrite, nil)
	s.CreateUser(ctx, NewUser{Username: "admin2", Password: "admin1234", Role: RoleAdmin})
	s.DeleteUser(ctx, other.ID)
	if _, _, err := s.LookupToken(ctx, sec2); !errors.Is(err, ErrNotFound) {
		t.Error("token of deleted user should be gone")
	}
}

func TestRateLimiter(t *testing.T) {
	now := time.Now()
	l := NewRateLimiter(3, time.Minute)
	l.Now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if l.Blocked("a") {
			t.Fatalf("attempt %d should be allowed", i)
		}
		l.Fail("a")
	}
	if !l.Blocked("a") {
		t.Error("after 3 failures the key should be blocked")
	}
	if l.Blocked("b") {
		t.Error("other key unaffected")
	}
	// Successes do not count: Blocked alone never changes state.
	for i := 0; i < 100; i++ {
		l.Blocked("b")
	}
	if l.Blocked("b") {
		t.Error("checking must not count as a failure")
	}
	l.Reset("a")
	if l.Blocked("a") {
		t.Error("reset should unblock")
	}
	l.Fail("a")
	l.Fail("a")
	l.Fail("a")
	now = now.Add(61 * time.Second)
	if l.Blocked("a") {
		t.Error("window should reset")
	}
	// Bounded table: many distinct keys never exceed MaxKeys.
	l.MaxKeys = 100
	for i := 0; i < 1000; i++ {
		l.Fail(strconv.Itoa(i))
	}
	l.mu.Lock()
	n := len(l.buckets)
	l.mu.Unlock()
	if n > 100 {
		t.Errorf("table grew to %d entries", n)
	}
	// Allow keeps the old count-everything semantics.
	l2 := NewRateLimiter(2, time.Minute)
	if !l2.Allow("x") || !l2.Allow("x") || l2.Allow("x") {
		t.Error("Allow semantics")
	}
}

func TestClientIPResolver(t *testing.T) {
	res, err := NewClientIPResolver([]string{"10.0.0.0/8", "127.0.0.1", "fd00::/8"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClientIPResolver([]string{"not-an-ip"}); err == nil {
		t.Error("bad CIDR should fail")
	}
	cases := []struct {
		peer, xff, real, want string
	}{
		{"203.0.113.5:1", "1.2.3.4", "", "203.0.113.5"},     // untrusted peer: headers ignored
		{"10.1.2.3:1", "1.2.3.4", "", "1.2.3.4"},            // trusted peer: XFF used
		{"10.1.2.3:1", "1.2.3.4, 10.9.9.9", "", "1.2.3.4"},  // skip trusted hops from the right
		{"10.1.2.3:1", "9.9.9.9, 1.2.3.4", "", "1.2.3.4"},   // rightmost untrusted wins (client-controlled left part ignored)
		{"10.1.2.3:1", "garbage, 1.2.3.4", "", "1.2.3.4"},   // malformed left entry is never reached
		{"10.1.2.3:1", "1.2.3.4, garbage", "", "10.1.2.3"},  // malformed right entry: fall back to the peer
		{"10.1.2.3:1", "", "5.6.7.8", "5.6.7.8"},            // X-Real-IP
		{"10.1.2.3:1", "127.0.0.1", "10.0.0.5", "10.1.2.3"}, // N3: X-Real-IP ignored when XFF is present
		{"10.1.2.3:1", "", "", "10.1.2.3"},                  // nothing forwarded
		{"[fd00::1]:1", "2001:db8::9", "", "2001:db8::9"},   // IPv6 trusted
		{"[2001:db8::1]:1", "1.2.3.4", "", "2001:db8::1"},   // IPv6 untrusted
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		if got := res.ClientIP(r); got != c.want {
			t.Errorf("peer=%s xff=%q real=%q: got %s, want %s", c.peer, c.xff, c.real, got, c.want)
		}
	}
	var nilRes *ClientIPResolver
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.2.3:1"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if nilRes.ClientIP(r) != "10.1.2.3" {
		t.Error("nil resolver must ignore headers")
	}
	for ip, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "10.0.0.1": true, "172.16.5.5": true, "172.32.0.1": false, "192.168.1.9": true,
		"100.64.0.1": true, "100.127.255.255": true, "100.128.0.1": false, "fd12::1": true, "fe80::1": true,
		"8.8.8.8": false, "2001:db8::1": false, "nope": false,
	} {
		if IsPrivateAddr(ip) != want {
			t.Errorf("IsPrivateAddr(%s) = %v, want %v", ip, !want, want)
		}
	}
}

func TestMiddlewareModes(t *testing.T) {
	// Mode none: anonymous admin; mutations still need the CSRF header,
	// otherwise any web page could drive a LAN instance.
	none := None()
	var seen *Principal
	h := none.Authenticate(none.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = PrincipalFrom(r.Context())
	})))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("DELETE", "/x", nil))
	if rec.Code != 403 || seen != nil {
		t.Errorf("mode none without CSRF header: code=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 200 || seen == nil {
		t.Errorf("mode none GET: code=%d", rec.Code)
	}
	seen = nil
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/x", nil)
	req.Header.Set(ClientHeader, ClientValue)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || seen == nil || seen.User.Username != "anonymous" || !seen.IsAdmin() || seen.Via != ViaNone {
		t.Errorf("mode none: code=%d principal=%+v", rec.Code, seen)
	}

	// Mode local.
	s := newStore(t)
	ctx := context.Background()
	u, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})
	a := &Authenticator{Store: s, Mode: "local", SessionTTL: time.Hour}
	a.Deny = func(w http.ResponseWriter, status int, c, msg string) { w.WriteHeader(status); w.Write([]byte(c)) }
	h = a.Authenticate(a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = PrincipalFrom(r.Context())
	})))
	do := func(method string, hdr map[string]string) *httptest.ResponseRecorder {
		seen = nil
		req := httptest.NewRequest(method, "/x", nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", nil); rec.Code != 401 || rec.Body.String() != "unauthorized" {
		t.Errorf("anonymous: %d %s", rec.Code, rec.Body.String())
	}
	secret, _ := s.CreateSession(ctx, u.ID, time.Hour, "", "")
	cookie := CookieName + "=" + secret
	if rec := do("GET", map[string]string{"Cookie": cookie}); rec.Code != 200 || seen == nil || seen.Via != ViaSession || seen.SessionSecret != secret {
		t.Errorf("cookie GET: %d %+v", rec.Code, seen)
	}
	if rec := do("PUT", map[string]string{"Cookie": cookie}); rec.Code != 403 || rec.Body.String() != "csrf" {
		t.Errorf("cookie PUT without header: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", map[string]string{"Cookie": cookie, ClientHeader: ClientValue}); rec.Code != 200 {
		t.Errorf("cookie PUT with header: %d", rec.Code)
	}
	if rec := do("GET", map[string]string{"Cookie": CookieName + "=garbage"}); rec.Code != 401 {
		t.Errorf("bad cookie: %d", rec.Code)
	} else if sc := rec.Header().Get("Set-Cookie"); sc == "" || !contains(sc, "Max-Age=0") {
		t.Errorf("bad cookie should be cleared: %q", sc)
	}
	_, tokSecret, _ := s.CreateToken(ctx, u.ID, "t", LevelRead, nil)
	if rec := do("PUT", map[string]string{"Authorization": "Bearer " + tokSecret}); rec.Code != 200 || seen.Via != ViaBearer || seen.Scope != LevelRead || seen.CanWrite() {
		t.Errorf("bearer: %d %+v", rec.Code, seen)
	}
	if rec := do("GET", map[string]string{"Authorization": "Bearer foldstow_wrong"}); rec.Code != 401 {
		t.Errorf("bad bearer: %d", rec.Code)
	}
	// Session-only and admin middleware.
	hs := a.Authenticate(a.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Authorization", "Bearer "+tokSecret)
	rec = httptest.NewRecorder()
	hs.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("bearer on session-only endpoint: %d", rec.Code)
	}
	plain, _ := s.CreateUser(ctx, NewUser{Username: "plain", Password: "plain1234"})
	ps, _ := s.CreateSession(ctx, plain.ID, time.Hour, "", "")
	ha := a.Authenticate(a.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Cookie", CookieName+"="+ps)
	rec = httptest.NewRecorder()
	ha.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("non-admin on admin endpoint: %d", rec.Code)
	}

	// Secure flag follows TLS / X-Forwarded-Proto.
	rec = httptest.NewRecorder()
	a.SetSessionCookie(rec, httptest.NewRequest("GET", "/", nil), "s")
	if c := rec.Result().Cookies()[0]; c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 3600 || c.Path != "/" {
		t.Errorf("plain cookie = %+v", c)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	a.SetSessionCookie(rec, req, "s")
	if !rec.Result().Cookies()[0].Secure {
		t.Error("forwarded https should set Secure")
	}

	// Bootstrap only when empty.
	if err := a.Bootstrap(ctx, "boot", "bootpass1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUserByUsername(ctx, "boot"); !errors.Is(err, ErrNotFound) {
		t.Error("bootstrap must not create a user when users exist")
	}
	s2 := newStore(t)
	a2 := &Authenticator{Store: s2, Mode: "local", SessionTTL: time.Hour}
	if err := a2.Bootstrap(ctx, "boot", "bootpass1"); err != nil {
		t.Fatal(err)
	}
	if b, err := s2.GetUserByUsername(ctx, "boot"); err != nil || b.Role != RoleAdmin {
		t.Errorf("bootstrap admin: %v %v", b, err)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestIsPrivateAddrExcludesUnspecified(t *testing.T) {
	for _, ip := range []string{"0.0.0.0", "::"} {
		if IsPrivateAddr(ip) {
			t.Errorf("%s must not count as private", ip)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.2", "100.64.0.1", "fd00::1", "::1"} {
		if !IsPrivateAddr(ip) {
			t.Errorf("%s should be private", ip)
		}
	}
}

package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSharesStore(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	if v, _ := s.SchemaVersion(ctx); v != 3 {
		t.Errorf("schema version = %d", v)
	}
	u, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "dan", Password: "alexalexalex", DisplayName: "Alex"})

	hash, _ := HashPassword("pw")
	exp := now.Add(24 * time.Hour)
	max := 2
	sh, err := s.CreateShare(ctx, NewShare{SourceID: "demo", Path: "Photos/2026", IsDir: true, PasswordHash: hash, ExpiresAt: &exp, MaxDownloads: &max, CreatedBy: u.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Token) != 22 || !sh.HasPassword || !sh.IsDir || sh.ExpiresAt == nil || *sh.MaxDownloads != 2 || sh.Downloads != 0 ||
		sh.CreatedBy.Username != "dan" || sh.CreatedBy.DisplayName != "Alex" || sh.Disabled || sh.LastAccessAt != nil {
		t.Errorf("share = %+v", sh)
	}
	if sh.Expired(now) || sh.Exhausted() || *sh.DownloadsLeft() != 2 {
		t.Error("fresh share state wrong")
	}
	if sh.Expired(now.Add(25*time.Hour)) != true {
		t.Error("should be expired later")
	}
	// Validation.
	zero := 0
	if _, err := s.CreateShare(ctx, NewShare{SourceID: "demo", Path: "x", MaxDownloads: &zero, CreatedBy: u.ID}); !errors.Is(err, ErrBadInput) {
		t.Error("maxDownloads 0 should fail")
	}
	past := now.Add(-time.Hour)
	if _, err := s.CreateShare(ctx, NewShare{SourceID: "demo", Path: "x", ExpiresAt: &past, CreatedBy: u.ID}); !errors.Is(err, ErrBadInput) {
		t.Error("past expiry should fail")
	}
	// Lookup by token / id, list.
	got, err := s.GetShareByToken(ctx, sh.Token)
	if err != nil || got.ID != sh.ID || got.PasswordHash != hash {
		t.Errorf("by token: %+v %v", got, err)
	}
	if _, err := s.GetShareByToken(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Error("unknown token")
	}
	other, _ := s.CreateUser(ctx, NewUser{Username: "other", Password: "otherother"})
	s.CreateShare(ctx, NewShare{SourceID: "demo", Path: "file.txt", CreatedBy: other.ID})
	mine, _ := s.ListShares(ctx, u.ID)
	all, _ := s.ListShares(ctx, -1)
	if len(mine) != 1 || len(all) != 2 || all[0].CreatedBy.Username != "other" {
		t.Errorf("lists: mine=%d all=%d", len(mine), len(all))
	}
	// Mode-none style creator (id 0) shows as anonymous.
	anon, _ := s.CreateShare(ctx, NewShare{SourceID: "demo", Path: "a", CreatedBy: 0})
	if anon.CreatedBy.Username != "anonymous" {
		t.Errorf("anonymous creator = %+v", anon.CreatedBy)
	}

	// Downloads: 2 allowed, third exhausted.
	if n, err := s.CountDownload(ctx, sh.ID); err != nil || n != 1 {
		t.Errorf("count 1: %d %v", n, err)
	}
	if n, err := s.CountDownload(ctx, sh.ID); err != nil || n != 2 {
		t.Errorf("count 2: %d %v", n, err)
	}
	if _, err := s.CountDownload(ctx, sh.ID); !errors.Is(err, ErrExhausted) {
		t.Errorf("count 3: %v", err)
	}
	got, _ = s.GetShare(ctx, sh.ID)
	if !got.Exhausted() || *got.DownloadsLeft() != 0 {
		t.Error("should be exhausted")
	}
	// Touch throttled to once a minute.
	if err := s.TouchShare(ctx, got); err != nil || got.LastAccessAt == nil {
		t.Fatalf("touch: %v", err)
	}
	first := *got.LastAccessAt
	now = now.Add(30 * time.Second)
	s.TouchShare(ctx, got)
	if !got.LastAccessAt.Equal(first) {
		t.Error("touch within a minute should not update")
	}
	now = now.Add(31 * time.Second)
	s.TouchShare(ctx, got)
	if got.LastAccessAt.Equal(first) {
		t.Error("touch after a minute should update")
	}

	// Update: remove password, clear expiry, raise limit, disable.
	up, err := s.UpdateShare(ctx, sh.ID, ShareUpdate{SetPassword: true, PasswordHash: "", SetExpiresAt: true, ExpiresAt: nil, SetMaxDownloads: true, MaxDownloads: nil})
	if err != nil {
		t.Fatal(err)
	}
	if up.HasPassword || up.ExpiresAt != nil || up.MaxDownloads != nil || up.Exhausted() || up.DownloadsLeft() != nil {
		t.Errorf("after update = %+v", up)
	}
	dis := true
	up, _ = s.UpdateShare(ctx, sh.ID, ShareUpdate{Disabled: &dis})
	if !up.Disabled {
		t.Error("disable failed")
	}
	if _, err := s.UpdateShare(ctx, sh.ID, ShareUpdate{SetMaxDownloads: true, MaxDownloads: &zero}); !errors.Is(err, ErrBadInput) {
		t.Error("update maxDownloads 0 should fail")
	}
	if _, err := s.UpdateShare(ctx, 999, ShareUpdate{Disabled: &dis}); !errors.Is(err, ErrNotFound) {
		t.Error("update missing share")
	}
	// Delete; deleting a user removes their shares.
	if err := s.DeleteShare(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteShare(ctx, sh.ID); !errors.Is(err, ErrNotFound) {
		t.Error("double delete")
	}
	s.DeleteUser(ctx, other.ID)
	all, _ = s.ListShares(ctx, -1)
	if len(all) != 1 || all[0].ID != anon.ID {
		t.Errorf("after deleting user: %d shares", len(all))
	}
}

func TestSecretAndUnlock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secret")
	a, err := LoadOrCreateSecret(p)
	if err != nil || len(a) != 32 {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("secret mode = %v", fi.Mode().Perm())
	}
	b, _ := LoadOrCreateSecret(p)
	if string(a) != string(b) {
		t.Error("secret must be stable across loads")
	}
	now := time.Now()
	v := UnlockValue(a, "tok", "hash", now.Add(time.Hour))
	if !UnlockValid(a, "tok", "hash", v, now) || UnlockValid(a, "tok", "other", v, now) || UnlockValid(a, "tok", "hash", "", now) || UnlockValid(a, "tok2", "hash", v, now) {
		t.Error("unlock value checks wrong")
	}
	if UnlockValid([]byte("different-secret-different-secret"), "tok", "hash", v, now) {
		t.Error("other secret must not validate")
	}
	// S7: the expiry is enforced server-side and covered by the MAC.
	if UnlockValid(a, "tok", "hash", v, now.Add(2*time.Hour)) {
		t.Error("expired unlock value must not validate")
	}
	exp, mac, _ := strings.Cut(v, ".")
	later := strconv.FormatInt(now.Add(48*time.Hour).Unix(), 10)
	if UnlockValid(a, "tok", "hash", later+"."+mac, now) {
		t.Error("tampered expiry must not validate")
	}
	_ = exp
	if ShareCookieName("abc") != "foldstow_share_abc" {
		t.Error("cookie name")
	}
}

func TestMigrateFromV1(t *testing.T) {
	// Simulate a v1 database (no shares table) and check the upgrade.
	p := filepath.Join(t.TempDir(), "foldstow.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s.db.ExecContext(ctx, `DROP TABLE shares`)
	s.db.ExecContext(ctx, `DELETE FROM schema_version`)
	s.db.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (1)`)
	s.CreateFirstAdmin(ctx, NewUser{Username: "keep", Password: "keepkeepkeep"})
	s.Close()
	s, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.SchemaVersion(ctx); v != 3 {
		t.Errorf("version after upgrade = %d", v)
	}
	if _, err := s.CreateShare(ctx, NewShare{SourceID: "d", Path: "x", CreatedBy: 1}); err != nil {
		t.Errorf("shares table missing after upgrade: %v", err)
	}
	if n, _ := s.CountUsers(ctx); n != 1 {
		t.Error("users lost in upgrade")
	}
}

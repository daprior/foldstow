package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestUploadsStore(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	admin, _ := s.CreateFirstAdmin(ctx, NewUser{Username: "admin", Password: "admin1234"})
	other, _ := s.CreateUser(ctx, NewUser{Username: "other", Password: "otherother"})

	mod := now.Add(-time.Hour)
	u, err := s.CreateUpload(ctx, Upload{UserID: admin.ID, SourceID: "demo", Path: "Videos/big.mov", Size: 1 << 30, Overwrite: true, Modified: &mod, ExpiresAt: now.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !ValidUploadID(u.ID) || u.Offset != 0 || u.Size != 1<<30 || !u.Overwrite || u.Modified == nil || !u.Modified.Equal(mod) ||
		!u.CreatedAt.Equal(now) || !u.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Errorf("upload = %+v", u)
	}
	for _, bad := range []string{"", "..", "x", "../../etc/passwd", u.ID + "/"} {
		if ValidUploadID(bad) {
			t.Errorf("ValidUploadID(%q) should be false", bad)
		}
		if _, err := s.GetUpload(ctx, bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetUpload(%q) = %v", bad, err)
		}
	}
	if err := s.SetUploadOffset(ctx, u.ID, 8<<20); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetUpload(ctx, u.ID)
	if got.Offset != 8<<20 {
		t.Errorf("offset = %d", got.Offset)
	}
	if err := s.SetUploadOffset(ctx, "AAAAAAAAAAAAAAAAAAAAAA", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("set offset on missing: %v", err)
	}
	s.CreateUpload(ctx, Upload{UserID: other.ID, SourceID: "demo", Path: "o.bin", Size: 10, ExpiresAt: now.Add(time.Hour)})
	mine, _ := s.ListUploads(ctx, admin.ID)
	all, _ := s.ListUploads(ctx, -1)
	if len(mine) != 1 || len(all) != 2 {
		t.Errorf("lists: mine=%d all=%d", len(mine), len(all))
	}
	if err := s.DeleteUpload(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUpload(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("double delete: %v", err)
	}
	// Deleting a user drops their uploads.
	s.DeleteUser(ctx, other.ID)
	if all, _ = s.ListUploads(ctx, -1); len(all) != 0 {
		t.Errorf("uploads of deleted user remain: %d", len(all))
	}
}

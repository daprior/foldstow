package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"regexp"
	"time"
)

// Upload is an in-progress resumable upload. Path is relative to the base
// source root; Offset counts bytes durably written to the part file.
type Upload struct {
	ID        string
	UserID    int64
	SourceID  string
	Path      string
	Size      int64
	Offset    int64
	Overwrite bool
	Modified  *time.Time
	CreatedAt time.Time
	ExpiresAt time.Time
}

var uploadIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// NewUploadID returns a random 22-character URL-safe id.
func NewUploadID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ValidUploadID reports whether id has the NewUploadID shape.
func ValidUploadID(id string) bool { return uploadIDRe.MatchString(id) }

const uploadCols = `id, user_id, source_id, path, size, offset, overwrite, modified, created_at, expires_at`

func scanUpload(r rowScanner) (*Upload, error) {
	var u Upload
	var overwrite int
	var modified sql.NullString
	var created, expires string
	if err := r.Scan(&u.ID, &u.UserID, &u.SourceID, &u.Path, &u.Size, &u.Offset, &overwrite, &modified, &created, &expires); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.Overwrite = overwrite != 0
	u.Modified = parseTSPtr(modified)
	u.CreatedAt = parseTS(created)
	u.ExpiresAt = parseTS(expires)
	return &u, nil
}

// CreateUpload inserts a new upload row with offset 0.
func (s *Store) CreateUpload(ctx context.Context, u Upload) (*Upload, error) {
	if u.ID == "" {
		id, err := NewUploadID()
		if err != nil {
			return nil, err
		}
		u.ID = id
	}
	now := s.Now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO uploads (id, user_id, source_id, path, size, offset, overwrite, modified, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		u.ID, u.UserID, u.SourceID, u.Path, u.Size, boolInt(u.Overwrite), tsPtr(u.Modified), ts(now), ts(u.ExpiresAt))
	if err != nil {
		return nil, err
	}
	return s.GetUpload(ctx, u.ID)
}

// GetUpload fetches one upload.
func (s *Store) GetUpload(ctx context.Context, id string) (*Upload, error) {
	if !ValidUploadID(id) {
		return nil, ErrNotFound
	}
	return scanUpload(s.db.QueryRowContext(ctx, `SELECT `+uploadCols+` FROM uploads WHERE id = ?`, id))
}

// ListUploads returns uploads, newest first; userID < 0 means everyone's.
func (s *Store) ListUploads(ctx context.Context, userID int64) ([]*Upload, error) {
	q := `SELECT ` + uploadCols + ` FROM uploads `
	var args []any
	if userID >= 0 {
		q += `WHERE user_id = ? `
		args = append(args, userID)
	}
	q += `ORDER BY created_at DESC, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Upload{}
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetUploadOffset records how many bytes are durably on disk.
func (s *Store) SetUploadOffset(ctx context.Context, id string, offset int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE uploads SET offset = ? WHERE id = ?`, offset, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUpload removes an upload row.
func (s *Store) DeleteUpload(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

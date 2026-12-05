package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// ShareCreator is the embedded creator info in a Share.
type ShareCreator struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// Share is a public link to one file or folder. Path is relative to the
// base source root. PasswordHash is never serialised.
type Share struct {
	ID           int64        `json:"id"`
	Token        string       `json:"token"`
	SourceID     string       `json:"sourceId"`
	Path         string       `json:"path"`
	IsDir        bool         `json:"isDir"`
	HasPassword  bool         `json:"hasPassword"`
	ExpiresAt    *time.Time   `json:"expiresAt"`
	MaxDownloads *int         `json:"maxDownloads"`
	Downloads    int          `json:"downloads"`
	CreatedAt    time.Time    `json:"createdAt"`
	LastAccessAt *time.Time   `json:"lastAccessAt"`
	Disabled     bool         `json:"disabled"`
	CreatedBy    ShareCreator `json:"createdBy"`

	PasswordHash string `json:"-"`
}

// Expired reports whether the share's expiry has passed at now.
func (s *Share) Expired(now time.Time) bool {
	return s.ExpiresAt != nil && !now.Before(*s.ExpiresAt)
}

// Exhausted reports whether the download limit is used up.
func (s *Share) Exhausted() bool {
	return s.MaxDownloads != nil && s.Downloads >= *s.MaxDownloads
}

// DownloadsLeft returns the remaining downloads, nil when unlimited.
func (s *Share) DownloadsLeft() *int {
	if s.MaxDownloads == nil {
		return nil
	}
	n := *s.MaxDownloads - s.Downloads
	if n < 0 {
		n = 0
	}
	return &n
}

// ErrExhausted is returned by CountDownload when the limit is reached.
var ErrExhausted = errors.New("download limit reached")

// NewShare is the input for CreateShare.
type NewShare struct {
	SourceID     string
	Path         string
	IsDir        bool
	PasswordHash string // "" = no password
	ExpiresAt    *time.Time
	MaxDownloads *int
	CreatedBy    int64
}

// ShareUpdate holds optional changes. The Set* flags distinguish "clear"
// (set to nil) from "leave unchanged".
type ShareUpdate struct {
	SetPassword     bool
	PasswordHash    string // "" clears
	SetExpiresAt    bool
	ExpiresAt       *time.Time
	SetMaxDownloads bool
	MaxDownloads    *int
	Disabled        *bool
}

func newShareToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

const shareCols = `s.id, s.token, s.source_id, s.path, s.is_dir, s.password_hash, s.expires_at, s.max_downloads,
	s.downloads, s.created_by, s.created_at, s.last_access_at, s.disabled, u.username, u.display_name`

const shareFrom = ` FROM shares s LEFT JOIN users u ON u.id = s.created_by `

func scanShare(r rowScanner) (*Share, error) {
	var sh Share
	var isDir, disabled int
	var pw, expires, lastAccess, username, display sql.NullString
	var maxDl sql.NullInt64
	var created string
	if err := r.Scan(&sh.ID, &sh.Token, &sh.SourceID, &sh.Path, &isDir, &pw, &expires, &maxDl,
		&sh.Downloads, &sh.CreatedBy.ID, &created, &lastAccess, &disabled, &username, &display); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	sh.IsDir = isDir != 0
	sh.Disabled = disabled != 0
	sh.PasswordHash = pw.String
	sh.HasPassword = pw.Valid && pw.String != ""
	sh.ExpiresAt = parseTSPtr(expires)
	sh.LastAccessAt = parseTSPtr(lastAccess)
	sh.CreatedAt = parseTS(created)
	if maxDl.Valid {
		n := int(maxDl.Int64)
		sh.MaxDownloads = &n
	}
	if username.Valid {
		sh.CreatedBy.Username = username.String
		sh.CreatedBy.DisplayName = display.String
	} else {
		sh.CreatedBy.Username = Anonymous.Username
		sh.CreatedBy.DisplayName = Anonymous.DisplayName
	}
	return &sh, nil
}

// CreateShare inserts a share and returns it.
func (s *Store) CreateShare(ctx context.Context, in NewShare) (*Share, error) {
	if in.MaxDownloads != nil && *in.MaxDownloads < 1 {
		return nil, fmt.Errorf("%w: maxDownloads must be at least 1", ErrBadInput)
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.Now()) {
		return nil, fmt.Errorf("%w: expiresAt must be in the future", ErrBadInput)
	}
	var pw any
	if in.PasswordHash != "" {
		pw = in.PasswordHash
	}
	var maxDl any
	if in.MaxDownloads != nil {
		maxDl = *in.MaxDownloads
	}
	for attempt := 0; attempt < 3; attempt++ {
		token, err := newShareToken()
		if err != nil {
			return nil, err
		}
		res, err := s.db.ExecContext(ctx,
			`INSERT INTO shares (token, source_id, path, is_dir, password_hash, expires_at, max_downloads, created_by, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			token, in.SourceID, in.Path, boolInt(in.IsDir), pw, tsPtr(in.ExpiresAt), maxDl, in.CreatedBy, ts(s.Now()))
		if err != nil {
			if isUniqueViolation(err) {
				continue // astronomically unlikely token clash
			}
			return nil, err
		}
		id, _ := res.LastInsertId()
		return s.GetShare(ctx, id)
	}
	return nil, errors.New("could not allocate a unique share token")
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// GetShare fetches a share by id.
func (s *Store) GetShare(ctx context.Context, id int64) (*Share, error) {
	return scanShare(s.db.QueryRowContext(ctx, `SELECT `+shareCols+shareFrom+`WHERE s.id = ?`, id))
}

// GetShareByToken fetches a share by its public token.
func (s *Store) GetShareByToken(ctx context.Context, token string) (*Share, error) {
	if token == "" || len(token) > 64 {
		return nil, ErrNotFound
	}
	return scanShare(s.db.QueryRowContext(ctx, `SELECT `+shareCols+shareFrom+`WHERE s.token = ?`, token))
}

// ListShares returns shares, newest first; createdBy < 0 means everyone's.
func (s *Store) ListShares(ctx context.Context, createdBy int64) ([]*Share, error) {
	q := `SELECT ` + shareCols + shareFrom
	var args []any
	if createdBy >= 0 {
		q += `WHERE s.created_by = ? `
		args = append(args, createdBy)
	}
	q += `ORDER BY s.id DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Share{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// UpdateShare applies the changes.
func (s *Store) UpdateShare(ctx context.Context, id int64, up ShareUpdate) (*Share, error) {
	if up.SetMaxDownloads && up.MaxDownloads != nil && *up.MaxDownloads < 1 {
		return nil, fmt.Errorf("%w: maxDownloads must be at least 1", ErrBadInput)
	}
	if up.SetExpiresAt && up.ExpiresAt != nil && !up.ExpiresAt.After(s.Now()) {
		return nil, fmt.Errorf("%w: expiresAt must be in the future", ErrBadInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareCols+shareFrom+`WHERE s.id = ?`, id)); err != nil {
		return nil, err
	}
	if up.SetPassword {
		var pw any
		if up.PasswordHash != "" {
			pw = up.PasswordHash
		}
		if _, err := tx.ExecContext(ctx, `UPDATE shares SET password_hash = ? WHERE id = ?`, pw, id); err != nil {
			return nil, err
		}
	}
	if up.SetExpiresAt {
		if _, err := tx.ExecContext(ctx, `UPDATE shares SET expires_at = ? WHERE id = ?`, tsPtr(up.ExpiresAt), id); err != nil {
			return nil, err
		}
	}
	if up.SetMaxDownloads {
		var v any
		if up.MaxDownloads != nil {
			v = *up.MaxDownloads
		}
		if _, err := tx.ExecContext(ctx, `UPDATE shares SET max_downloads = ? WHERE id = ?`, v, id); err != nil {
			return nil, err
		}
	}
	if up.Disabled != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE shares SET disabled = ? WHERE id = ?`, boolInt(*up.Disabled), id); err != nil {
			return nil, err
		}
	}
	sh, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareCols+shareFrom+`WHERE s.id = ?`, id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return sh, nil
}

// DeleteShare removes a share.
func (s *Store) DeleteShare(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shares WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountDownload atomically increments downloads unless the limit is
// reached (ErrExhausted). It returns the new count.
func (s *Store) CountDownload(ctx context.Context, id int64) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE shares SET downloads = downloads + 1 WHERE id = ? AND (max_downloads IS NULL OR downloads < max_downloads)`, id)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrExhausted
	}
	var count int
	err = s.db.QueryRowContext(ctx, `SELECT downloads FROM shares WHERE id = ?`, id).Scan(&count)
	return count, err
}

// TouchShare updates last_access_at, at most once a minute.
func (s *Store) TouchShare(ctx context.Context, sh *Share) error {
	now := s.Now()
	if sh.LastAccessAt != nil && now.Sub(*sh.LastAccessAt) < time.Minute {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE shares SET last_access_at = ? WHERE id = ?`, ts(now), sh.ID)
	if err == nil {
		t := now.Local().Truncate(time.Second)
		sh.LastAccessAt = &t
	}
	return err
}

// --- server secret and unlock cookies ---

// LoadOrCreateSecret returns the 32-byte server secret stored at path,
// creating it (mode 0600) on first use.
func LoadOrCreateSecret(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		if len(b) >= 32 {
			return b[:32], nil
		}
		return nil, fmt.Errorf("%s: secret is too short; delete it to regenerate", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return b, nil
}

// ShareCookieName returns the unlock cookie name for a token.
func ShareCookieName(token string) string { return "foldstow_share_" + token }

// UnlockTTL is how long an unlock cookie stays valid server-side.
const UnlockTTL = 24 * time.Hour

// UnlockValue computes the unlock cookie value "<expiry>.<mac>": the expiry
// (unix seconds) is covered by the HMAC-SHA256 over token, password hash and
// expiry, so it cannot be extended by the client. Changing the password
// invalidates old cookies.
func UnlockValue(secret []byte, token, passwordHash string, expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	return exp + "." + unlockMAC(secret, token, passwordHash, exp)
}

func unlockMAC(secret []byte, token, passwordHash, exp string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(token))
	m.Write([]byte{0})
	m.Write([]byte(passwordHash))
	m.Write([]byte{0})
	m.Write([]byte(exp))
	return hex.EncodeToString(m.Sum(nil))
}

// UnlockValid checks a presented cookie value: well-formed, MAC valid
// (constant time) and not expired at now.
func UnlockValid(secret []byte, token, passwordHash, presented string, now time.Time) bool {
	exp, mac, ok := strings.Cut(presented, ".")
	if !ok || exp == "" || mac == "" {
		return false
	}
	want := unlockMAC(secret, token, passwordHash, exp)
	// hmac.Equal alone: a short-circuiting comparison in front of it would
	// reintroduce the timing side channel it exists to avoid.
	if !hmac.Equal([]byte(strings.ToLower(mac)), []byte(want)) {
		return false
	}
	n, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && now.Unix() < n
}

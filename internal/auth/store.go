// Package auth implements Foldstow's local users: an SQLite store (users,
// grants, sessions, API tokens), argon2id passwords and the HTTP middleware
// that turns cookies and bearer tokens into a request Principal.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaV1 string

//go:embed schema_v2.sql
var schemaV2 string

//go:embed schema_v3.sql
var schemaV3 string

// migrations[i] brings the schema to version i+1. Each is idempotent.
var migrations = []string{schemaV1, schemaV2, schemaV3}

var schemaVersion = len(migrations)

// Roles, levels and scopes.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	LevelRead  = "read"
	LevelWrite = "write"

	TokenPrefix    = "foldstow_"
	tokenPrefixLen = len(TokenPrefix) + 4 // "foldstow_" + 4 characters, shown in the UI
)

// Errors returned by the store.
var (
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("username already exists")
	ErrLastAdmin          = errors.New("cannot remove the last admin")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAlreadySetup       = errors.New("setup already completed")
	ErrBadInput           = errors.New("bad input")
)

// User is the API user shape.
type User struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"displayName"`
	Role        string     `json:"role"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	Grants      []Grant    `json:"grants"`

	passwordHash string
}

// IsAdmin reports whether the user has the admin role.
func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleAdmin }

// GrantFor returns the user's grant for a source, if any.
func (u *User) GrantFor(sourceID string) (Grant, bool) {
	for _, g := range u.Grants {
		if g.SourceID == sourceID {
			return g, true
		}
	}
	return Grant{}, false
}

// CanWriteSomething reports whether the user could ever write (used to cap
// token scopes).
func (u *User) CanWriteSomething() bool {
	if u.IsAdmin() {
		return true
	}
	for _, g := range u.Grants {
		if g.Level == LevelWrite {
			return true
		}
	}
	return false
}

// Grant scopes a user to a source.
type Grant struct {
	SourceID string `json:"sourceId"`
	Level    string `json:"level"`
	Path     string `json:"path"`
}

// Token is the API token shape (never includes the secret).
type Token struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	UserID     int64      `json:"-"`
}

// Session is a browser session.
type Session struct {
	ID         int64
	UserID     int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
}

// Store is the SQLite-backed user database.
type Store struct {
	db *sql.DB
	// Now is the clock (overridable in tests).
	Now func() time.Time
	// RenewAfter is how long after the last activity a session's expiry is
	// pushed forward again (sliding window granularity).
	RenewAfter time.Duration
}

// Open opens (creating if needed) the database at path and migrates it.
// Use ":memory:" for tests.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?" + url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"},
	}.Encode()
	if path == ":memory:" {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A single connection: SQLite has one writer anyway and this keeps the
	// in-memory database (tests) consistent.
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(0)
	s := &Store{db: db, Now: time.Now, RenewAfter: time.Hour}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	ctx := context.Background()
	// The version table itself lives in migration 1; create it first so the
	// version query works on an empty database.
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	current := 0
	if v.Valid {
		current = int(v.Int64)
	}
	if current > schemaVersion {
		return fmt.Errorf("database schema version %d is newer than this build (%d)", current, schemaVersion)
	}
	for i := current; i < schemaVersion; i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM schema_version`); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the applied schema version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_version`).Scan(&v)
	return v, err
}

// --- time helpers: stored as RFC3339Nano UTC text ---

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func tsPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}

func parseTS(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.Local().Truncate(time.Second)
}

func parseTSPtr(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t := parseTS(s.String)
	return &t
}

// --- users ---

// NewUser is the input for CreateUser.
type NewUser struct {
	Username    string
	Password    string
	DisplayName string
	Role        string
	Grants      []Grant
}

const userCols = `id, username, display_name, password_hash, role, disabled, created_at, last_login_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanUser(r rowScanner) (*User, error) {
	var u User
	var created string
	var lastLogin sql.NullString
	var disabled int
	if err := r.Scan(&u.ID, &u.Username, &u.DisplayName, &u.passwordHash, &u.Role, &disabled, &created, &lastLogin); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.Disabled = disabled != 0
	u.CreatedAt = parseTS(created)
	u.LastLoginAt = parseTSPtr(lastLogin)
	u.Grants = []Grant{}
	return &u, nil
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func loadGrants(ctx context.Context, q querier, u *User) error {
	rows, err := q.QueryContext(ctx, `SELECT source_id, level, path FROM grants WHERE user_id = ? ORDER BY source_id`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	u.Grants = []Grant{}
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.SourceID, &g.Level, &g.Path); err != nil {
			return err
		}
		u.Grants = append(u.Grants, g)
	}
	return rows.Err()
}

func validateGrants(grants []Grant) error {
	seen := map[string]bool{}
	for _, g := range grants {
		if g.SourceID == "" {
			return fmt.Errorf("%w: grant sourceId is empty", ErrBadInput)
		}
		if g.Level != LevelRead && g.Level != LevelWrite {
			return fmt.Errorf("%w: grant level must be read or write", ErrBadInput)
		}
		if seen[g.SourceID] {
			return fmt.Errorf("%w: duplicate grant for source %s", ErrBadInput, g.SourceID)
		}
		seen[g.SourceID] = true
	}
	return nil
}

func replaceGrants(ctx context.Context, q querier, userID int64, grants []Grant) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM grants WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, g := range grants {
		if _, err := q.ExecContext(ctx, `INSERT INTO grants (user_id, source_id, level, path) VALUES (?, ?, ?, ?)`,
			userID, g.SourceID, g.Level, g.Path); err != nil {
			return err
		}
	}
	return nil
}

// CountUsers returns the number of users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// SetupRequired reports whether no users exist yet.
func (s *Store) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.CountUsers(ctx)
	return n == 0, err
}

// CreateUser creates a user. Validation of username/password is applied.
func (s *Store) CreateUser(ctx context.Context, in NewUser) (*User, error) {
	return s.createUser(ctx, in, false)
}

// CreateFirstAdmin creates the initial admin, but only while the database
// has no users (ErrAlreadySetup otherwise). The role is forced to admin.
func (s *Store) CreateFirstAdmin(ctx context.Context, in NewUser) (*User, error) {
	in.Role = RoleAdmin
	in.Grants = nil
	return s.createUser(ctx, in, true)
}

func (s *Store) createUser(ctx context.Context, in NewUser, onlyIfEmpty bool) (*User, error) {
	username, err := NormalizeUsername(in.Username)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	if err := ValidatePassword(in.Password); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	if in.Role == "" {
		in.Role = RoleUser
	}
	if in.Role != RoleAdmin && in.Role != RoleUser {
		return nil, fmt.Errorf("%w: role must be admin or user", ErrBadInput)
	}
	if in.Role == RoleAdmin {
		in.Grants = nil // admins have implicit full access
	}
	if err := validateGrants(in.Grants); err != nil {
		return nil, err
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = username
	}
	if len([]rune(display)) > MaxName {
		return nil, fmt.Errorf("%w: displayName is too long", ErrBadInput)
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if onlyIfEmpty {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, ErrAlreadySetup
		}
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO users (username, display_name, password_hash, role, disabled, created_at) VALUES (?, ?, ?, ?, 0, ?)`,
		username, display, hash, in.Role, ts(s.Now()))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := replaceGrants(ctx, tx, id, in.Grants); err != nil {
		return nil, err
	}
	u, err := getUser(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func getUser(ctx context.Context, q querier, id int64) (*User, error) {
	u, err := scanUser(q.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	if err := loadGrants(ctx, q, u); err != nil {
		return nil, err
	}
	return u, nil
}

// GetUser fetches a user with grants.
func (s *Store) GetUser(ctx context.Context, id int64) (*User, error) {
	return getUser(ctx, s.db, id)
}

// GetUserByUsername fetches a user by (case-insensitive) username.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, strings.ToLower(strings.TrimSpace(username))))
	if err != nil {
		return nil, err
	}
	if err := loadGrants(ctx, s.db, u); err != nil {
		return nil, err
	}
	return u, nil
}

// ListUsers returns all users ordered by username.
func (s *Store) ListUsers(ctx context.Context) ([]*User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	var users []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		users = append(users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, u := range users {
		if err := loadGrants(ctx, s.db, u); err != nil {
			return nil, err
		}
	}
	if users == nil {
		users = []*User{}
	}
	return users, nil
}

// UserUpdate holds optional changes for UpdateUser. Nil means unchanged.
type UserUpdate struct {
	DisplayName *string
	Role        *string
	Disabled    *bool
	Password    *string
	Grants      *[]Grant
	// RevokeTokens deletes the user's API tokens (an admin password reset
	// should cut off a possibly compromised account completely).
	RevokeTokens bool
}

// UpdateUser applies the changes. Demoting or disabling the last active
// admin fails with ErrLastAdmin. Disabling a user or changing their password
// invalidates their sessions (keepSession, if non-empty, is the hash of a
// session to keep, e.g. the caller's own).
func (s *Store) UpdateUser(ctx context.Context, id int64, up UserUpdate, keepSessionHash string) (*User, error) {
	if up.DisplayName != nil {
		d := strings.TrimSpace(*up.DisplayName)
		if d == "" || len([]rune(d)) > MaxName {
			return nil, fmt.Errorf("%w: displayName must be 1-%d characters", ErrBadInput, MaxName)
		}
		up.DisplayName = &d
	}
	if up.Role != nil && *up.Role != RoleAdmin && *up.Role != RoleUser {
		return nil, fmt.Errorf("%w: role must be admin or user", ErrBadInput)
	}
	if up.Password != nil {
		if err := ValidatePassword(*up.Password); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
		}
	}
	if up.Grants != nil {
		if err := validateGrants(*up.Grants); err != nil {
			return nil, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	u, err := getUser(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	losingAdmin := u.Role == RoleAdmin && !u.Disabled &&
		((up.Role != nil && *up.Role != RoleAdmin) || (up.Disabled != nil && *up.Disabled))
	if losingAdmin {
		var others int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id <> ?`, id).Scan(&others); err != nil {
			return nil, err
		}
		if others == 0 {
			return nil, ErrLastAdmin
		}
	}
	if up.DisplayName != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET display_name = ? WHERE id = ?`, *up.DisplayName, id); err != nil {
			return nil, err
		}
	}
	if up.Role != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, *up.Role, id); err != nil {
			return nil, err
		}
		if *up.Role == RoleAdmin {
			// Admins have implicit access; drop explicit grants.
			if _, err := tx.ExecContext(ctx, `DELETE FROM grants WHERE user_id = ?`, id); err != nil {
				return nil, err
			}
		}
	}
	if up.Disabled != nil {
		d := 0
		if *up.Disabled {
			d = 1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled = ? WHERE id = ?`, d, id); err != nil {
			return nil, err
		}
		if *up.Disabled {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
				return nil, err
			}
		}
	}
	if up.Password != nil {
		hash, err := HashPassword(*up.Password)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, id, keepSessionHash); err != nil {
			return nil, err
		}
	}
	if up.RevokeTokens {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE user_id = ?`, id); err != nil {
			return nil, err
		}
	}
	if up.Grants != nil {
		role := u.Role
		if up.Role != nil {
			role = *up.Role
		}
		grants := *up.Grants
		if role == RoleAdmin {
			grants = nil
		}
		if err := replaceGrants(ctx, tx, id, grants); err != nil {
			return nil, err
		}
	}
	u, err = getUser(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return u, nil
}

// DeleteUser deletes a user and (via cascade) their grants, sessions and
// tokens. Deleting the last active admin fails with ErrLastAdmin.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := getUser(ctx, tx, id)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin && !u.Disabled {
		var others int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id <> ?`, id).Scan(&others); err != nil {
			return err
		}
		if others == 0 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM shares WHERE created_by = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Authenticate checks username/password. Unknown, disabled and wrong
// password all return ErrInvalidCredentials. On success last_login_at is set.
func (s *Store) Authenticate(ctx context.Context, username, password string) (*User, error) {
	u, err := s.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Burn comparable time so user enumeration via timing is harder.
			VerifyPassword(dummyHash, password)
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !VerifyPassword(u.passwordHash, password) || u.Disabled {
		return nil, ErrInvalidCredentials
	}
	now := s.Now()
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, ts(now), u.ID); err != nil {
		return nil, err
	}
	t := now.Local().Truncate(time.Second)
	u.LastLoginAt = &t
	return u, nil
}

// CheckPassword verifies a password for an already-loaded user.
func (s *Store) CheckPassword(u *User, password string) bool {
	return VerifyPassword(u.passwordHash, password)
}

var dummyHash = func() string {
	h, _ := HashPassword("dummy-password-for-timing")
	return h
}()

// --- secrets ---

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashSecret returns the hex sha256 of a session or token secret.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// --- sessions ---

// CreateSession creates a session for the user and returns its secret.
func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration, userAgent, ip string) (string, error) {
	secret, err := randomSecret()
	if err != nil {
		return "", err
	}
	now := s.Now()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at, user_agent, ip) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		HashSecret(secret), userID, ts(now), ts(now.Add(ttl)), ts(now), truncate(userAgent, 256), truncate(ip, 64))
	if err != nil {
		return "", err
	}
	return secret, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// LookupSession resolves a session secret to its user. Expired sessions are
// deleted and reported as ErrNotFound; disabled users are ErrNotFound too.
// renewed is true when the sliding expiry was pushed forward (the caller
// should re-issue the cookie).
func (s *Store) LookupSession(ctx context.Context, secret string, ttl time.Duration) (u *User, sess *Session, renewed bool, err error) {
	hash := HashSecret(secret)
	var created, expires, lastSeen string
	sess = &Session{}
	err = s.db.QueryRowContext(ctx, `SELECT id, user_id, created_at, expires_at, last_seen_at FROM sessions WHERE token_hash = ?`, hash).
		Scan(&sess.ID, &sess.UserID, &created, &expires, &lastSeen)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, ErrNotFound
		}
		return nil, nil, false, err
	}
	sess.CreatedAt, sess.ExpiresAt, sess.LastSeenAt = parseTS(created), parseTS(expires), parseTS(lastSeen)
	now := s.Now()
	if !now.Before(sess.ExpiresAt) {
		s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sess.ID)
		return nil, nil, false, ErrNotFound
	}
	u, err = s.GetUser(ctx, sess.UserID)
	if err != nil {
		return nil, nil, false, err
	}
	if u.Disabled {
		return nil, nil, false, ErrNotFound
	}
	if now.Sub(sess.LastSeenAt) >= s.RenewAfter {
		sess.ExpiresAt = now.Add(ttl)
		sess.LastSeenAt = now
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at = ?, last_seen_at = ? WHERE id = ?`, ts(sess.ExpiresAt), ts(now), sess.ID); err != nil {
			return nil, nil, false, err
		}
		renewed = true
	}
	return u, sess, renewed, nil
}

// DeleteSession removes a session by secret.
func (s *Store) DeleteSession(ctx context.Context, secret string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, HashSecret(secret))
	return err
}

// --- API tokens ---

// CreateToken creates an API token and returns it with the one-time secret.
func (s *Store) CreateToken(ctx context.Context, userID int64, name, scope string, expiresAt *time.Time) (*Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > MaxName {
		return nil, "", fmt.Errorf("%w: name must be 1-%d characters", ErrBadInput, MaxName)
	}
	if scope != LevelRead && scope != LevelWrite {
		return nil, "", fmt.Errorf("%w: scope must be read or write", ErrBadInput)
	}
	now := s.Now()
	if expiresAt != nil && !expiresAt.After(now) {
		return nil, "", fmt.Errorf("%w: expiresAt must be in the future", ErrBadInput)
	}
	raw, err := randomSecret()
	if err != nil {
		return nil, "", err
	}
	secret := TokenPrefix + raw
	prefix := secret[:tokenPrefixLen]
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO tokens (user_id, name, scope, prefix, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, name, scope, prefix, HashSecret(secret), ts(now), tsPtr(expiresAt))
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	t, err := s.getToken(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return t, secret, nil
}

const tokenCols = `id, user_id, name, scope, prefix, created_at, expires_at, last_used_at`

func scanToken(r rowScanner) (*Token, error) {
	var t Token
	var created string
	var expires, lastUsed sql.NullString
	if err := r.Scan(&t.ID, &t.UserID, &t.Name, &t.Scope, &t.Prefix, &created, &expires, &lastUsed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	t.CreatedAt = parseTS(created)
	t.ExpiresAt = parseTSPtr(expires)
	t.LastUsedAt = parseTSPtr(lastUsed)
	return &t, nil
}

func (s *Store) getToken(ctx context.Context, id int64) (*Token, error) {
	return scanToken(s.db.QueryRowContext(ctx, `SELECT `+tokenCols+` FROM tokens WHERE id = ?`, id))
}

// ListTokens returns a user's tokens.
func (s *Store) ListTokens(ctx context.Context, userID int64) ([]*Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+tokenCols+` FROM tokens WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Token{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken deletes a token owned by userID (ErrNotFound otherwise).
func (s *Store) DeleteToken(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LookupToken resolves a bearer secret to its user and token. Expired tokens
// and disabled users are ErrNotFound. last_used_at is updated at most once a
// minute.
func (s *Store) LookupToken(ctx context.Context, secret string) (*User, *Token, error) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return nil, nil, ErrNotFound
	}
	t, err := scanToken(s.db.QueryRowContext(ctx, `SELECT `+tokenCols+` FROM tokens WHERE token_hash = ?`, HashSecret(secret)))
	if err != nil {
		return nil, nil, err
	}
	now := s.Now()
	if t.ExpiresAt != nil && !now.Before(*t.ExpiresAt) {
		return nil, nil, ErrNotFound
	}
	u, err := s.GetUser(ctx, t.UserID)
	if err != nil {
		return nil, nil, err
	}
	if u.Disabled {
		return nil, nil, ErrNotFound
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > time.Minute {
		if _, err := s.db.ExecContext(ctx, `UPDATE tokens SET last_used_at = ? WHERE id = ?`, ts(now), t.ID); err != nil {
			return nil, nil, err
		}
		n := now.Local().Truncate(time.Second)
		t.LastUsedAt = &n
	}
	return u, t, nil
}

// PurgeExpired deletes expired sessions. Safe to call at start-up.
func (s *Store) PurgeExpired(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, ts(s.Now()))
	return err
}

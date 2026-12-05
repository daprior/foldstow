// Package config loads Foldstow's configuration from a YAML file and applies
// environment and flag overrides on top of it.
//
// Precedence (highest first): flags > environment > config file > defaults.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Defaults.
const (
	DefaultPort    = 8080
	DefaultAddress = "0.0.0.0"
	DefaultDataDir = "./data"
)

// Server holds the HTTP server settings.
type Server struct {
	Port    int    `yaml:"port"`
	Address string `yaml:"address"`
	DataDir string `yaml:"dataDir"`
	// BaseURL is an optional URL prefix (e.g. "/foldstow") when Foldstow is served
	// under a sub-path behind a reverse proxy.
	BaseURL string `yaml:"baseURL"`
	// TrustedProxies lists reverse-proxy addresses (IPs or CIDRs). Only when
	// the direct peer is one of them are X-Forwarded-For / X-Real-IP used
	// for the client IP (rate limits, setup restriction, logs).
	TrustedProxies []string `yaml:"trustedProxies"`
}

// Source is one browsable directory.
type Source struct {
	// ID is the URL-safe slug derived from Name. It is filled in by
	// AssignIDs and is not read from the config file.
	ID       string `yaml:"-"`
	Name     string `yaml:"name"`
	Path     string `yaml:"path"`
	ReadOnly bool   `yaml:"readOnly"`
}

// Auth holds the authentication settings.
type Auth struct {
	// Mode is "local" (users in SQLite, the default) or "none" (no login,
	// everybody is an anonymous admin).
	Mode        string    `yaml:"mode"`
	SessionDays int       `yaml:"sessionDays"`
	Admin       AdminBoot `yaml:"admin"`
	// AllowPublicSetup lets the first-run setup endpoint be used from any
	// address. By default it only answers loopback, private, CGNAT and ULA
	// clients, so an unclaimed instance on the internet cannot be taken over.
	AllowPublicSetup bool `yaml:"allowPublicSetup"`
}

// AdminBoot optionally creates the first admin at start-up when the user
// database is empty.
type AdminBoot struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Auth modes.
const (
	AuthLocal = "local"
	AuthNone  = "none"

	DefaultSessionDays = 30
)

// Trash configures the per-source trash folder.
type Trash struct {
	// Enabled is a pointer so an explicit "false" can be told from "unset".
	Enabled *bool `yaml:"enabled"`
	// RetentionDays is how long trashed items are kept; 0 keeps them forever.
	RetentionDays *int `yaml:"retentionDays"`
}

// DefaultTrashDays is the default retention.
const DefaultTrashDays = 30

// TrashEnabled reports the effective setting.
func (t Trash) TrashEnabled() bool { return t.Enabled == nil || *t.Enabled }

// TrashRetentionDays reports the effective retention.
func (t Trash) TrashRetentionDays() int {
	if t.RetentionDays == nil {
		return DefaultTrashDays
	}
	return *t.RetentionDays
}

// Config is the full configuration.
type Config struct {
	Server  Server   `yaml:"server"`
	Auth    Auth     `yaml:"auth"`
	Trash   Trash    `yaml:"trash"`
	Sources []Source `yaml:"sources"`
}

// Default returns a Config populated with the built-in defaults and no sources.
func Default() *Config {
	return &Config{
		Server: Server{
			Port:    DefaultPort,
			Address: DefaultAddress,
			DataDir: DefaultDataDir,
		},
		Auth: Auth{Mode: AuthLocal, SessionDays: DefaultSessionDays},
	}
}

// LoadFile reads a YAML config file into cfg, replacing only the fields the
// file sets. Sources listed in the file replace cfg.Sources entirely.
func LoadFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return parseYAML(data, cfg)
}

func parseYAML(data []byte, cfg *Config) error {
	var file Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		// io.EOF means an empty document, which is fine.
		return fmt.Errorf("parse config: %w", err)
	}
	if file.Server.Port != 0 {
		cfg.Server.Port = file.Server.Port
	}
	if file.Server.Address != "" {
		cfg.Server.Address = file.Server.Address
	}
	if file.Server.DataDir != "" {
		cfg.Server.DataDir = file.Server.DataDir
	}
	if file.Server.BaseURL != "" {
		cfg.Server.BaseURL = file.Server.BaseURL
	}
	if file.Auth.Mode != "" {
		cfg.Auth.Mode = file.Auth.Mode
	}
	if file.Auth.SessionDays != 0 {
		cfg.Auth.SessionDays = file.Auth.SessionDays
	}
	if file.Auth.Admin.Username != "" {
		cfg.Auth.Admin.Username = file.Auth.Admin.Username
	}
	if file.Auth.Admin.Password != "" {
		cfg.Auth.Admin.Password = file.Auth.Admin.Password
	}
	if file.Auth.AllowPublicSetup {
		cfg.Auth.AllowPublicSetup = true
	}
	if len(file.Server.TrustedProxies) > 0 {
		cfg.Server.TrustedProxies = file.Server.TrustedProxies
	}
	if file.Trash.Enabled != nil {
		cfg.Trash.Enabled = file.Trash.Enabled
	}
	if file.Trash.RetentionDays != nil {
		cfg.Trash.RetentionDays = file.Trash.RetentionDays
	}
	if len(file.Sources) > 0 {
		cfg.Sources = file.Sources
	}
	return nil
}

// Overrides holds optional values that take precedence over the config
// file. Nil pointers mean "not set".
type Overrides struct {
	Port    *int
	Address *string
	DataDir *string
	// Sources, when non-nil, replaces the whole source list.
	Sources []Source

	AuthMode         *string
	AdminUser        *string
	AdminPassword    *string
	TrashDays        *int
	TrustedProxies   []string
	AllowPublicSetup *bool
}

// Apply writes the set fields of o into cfg.
func (o Overrides) Apply(cfg *Config) {
	if o.Port != nil {
		cfg.Server.Port = *o.Port
	}
	if o.Address != nil {
		cfg.Server.Address = *o.Address
	}
	if o.DataDir != nil {
		cfg.Server.DataDir = *o.DataDir
	}
	if o.Sources != nil {
		cfg.Sources = o.Sources
	}
	if o.AuthMode != nil {
		cfg.Auth.Mode = *o.AuthMode
	}
	if o.AdminUser != nil {
		cfg.Auth.Admin.Username = *o.AdminUser
	}
	if o.AdminPassword != nil {
		cfg.Auth.Admin.Password = *o.AdminPassword
	}
	if o.TrashDays != nil {
		cfg.Trash.RetentionDays = o.TrashDays
	}
	if o.TrustedProxies != nil {
		cfg.Server.TrustedProxies = o.TrustedProxies
	}
	if o.AllowPublicSetup != nil {
		cfg.Auth.AllowPublicSetup = *o.AllowPublicSetup
	}
}

// FromEnv builds Overrides from the FOLDSTOW_* environment variables.
// It returns an error when a variable is set but malformed.
func FromEnv(getenv func(string) string) (Overrides, error) {
	var o Overrides
	if v := getenv("FOLDSTOW_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			return o, fmt.Errorf("FOLDSTOW_PORT: %q is not a valid port", v)
		}
		o.Port = &p
	}
	if v := getenv("FOLDSTOW_ADDRESS"); v != "" {
		o.Address = &v
	}
	if v := getenv("FOLDSTOW_DATA_DIR"); v != "" {
		o.DataDir = &v
	}
	if v := getenv("FOLDSTOW_AUTH_MODE"); v != "" {
		o.AuthMode = &v
	}
	if v := getenv("FOLDSTOW_ADMIN_USER"); v != "" {
		o.AdminUser = &v
	}
	if v := getenv("FOLDSTOW_ADMIN_PASSWORD"); v != "" {
		o.AdminPassword = &v
	}
	if v := getenv("FOLDSTOW_TRUSTED_PROXIES"); v != "" {
		var list []string
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				list = append(list, p)
			}
		}
		o.TrustedProxies = list
	}
	if v := getenv("FOLDSTOW_ALLOW_PUBLIC_SETUP"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return o, fmt.Errorf("FOLDSTOW_ALLOW_PUBLIC_SETUP: %q is not a boolean", v)
		}
		o.AllowPublicSetup = &b
	}
	if v := getenv("FOLDSTOW_TRASH_DAYS"); v != "" {
		d, err := strconv.Atoi(v)
		if err != nil || d < 0 {
			return o, fmt.Errorf("FOLDSTOW_TRASH_DAYS: %q is not a non-negative integer", v)
		}
		o.TrashDays = &d
	}
	if v := getenv("FOLDSTOW_SOURCES"); v != "" {
		srcs, err := ParseSourceList(v)
		if err != nil {
			return o, fmt.Errorf("FOLDSTOW_SOURCES: %w", err)
		}
		o.Sources = srcs
	}
	return o, nil
}

// ParseSourceSpec parses "Name=/abs/path" (optionally "Name=/abs/path:ro").
func ParseSourceSpec(spec string) (Source, error) {
	name, path, ok := strings.Cut(spec, "=")
	if !ok {
		return Source{}, fmt.Errorf("%q: expected Name=/path", spec)
	}
	name = strings.TrimSpace(name)
	path = strings.TrimSpace(path)
	ro := false
	if strings.HasSuffix(path, ":ro") {
		ro = true
		path = strings.TrimSuffix(path, ":ro")
	}
	if name == "" {
		return Source{}, fmt.Errorf("%q: source name is empty", spec)
	}
	if path == "" {
		return Source{}, fmt.Errorf("%q: source path is empty", spec)
	}
	return Source{Name: name, Path: path, ReadOnly: ro}, nil
}

// ParseSourceList parses "Name=/path;Other=/path2".
func ParseSourceList(list string) ([]Source, error) {
	var out []Source
	for _, part := range strings.Split(list, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		s, err := ParseSourceSpec(part)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, errors.New("no sources given")
	}
	return out, nil
}

// Slug turns a display name into a URL-safe identifier: lowercase, runs of
// non-alphanumerics collapsed into "-", trimmed. Danish letters are
// transliterated so "Ø-tur" becomes "o-tur". An empty result becomes "source".
func Slug(name string) string {
	var b strings.Builder
	lastDash := true // suppress leading dash
	for _, r := range strings.ToLower(name) {
		switch r {
		case 'æ':
			b.WriteString("ae")
			lastDash = false
			continue
		case 'ø', 'ö':
			b.WriteString("o")
			lastDash = false
			continue
		case 'å', 'ä':
			b.WriteString("a")
			lastDash = false
			continue
		case 'ü':
			b.WriteString("u")
			lastDash = false
			continue
		case 'ß':
			b.WriteString("ss")
			lastDash = false
			continue
		}
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if s == "" {
		return "source"
	}
	return s
}

// AssignIDs fills in Source.ID for every source, de-duplicating clashes with
// "-2", "-3", ... suffixes in list order.
func AssignIDs(sources []Source) {
	seen := map[string]bool{}
	for i := range sources {
		base := Slug(sources[i].Name)
		id := base
		for n := 2; seen[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		seen[id] = true
		sources[i].ID = id
	}
}

// Validate checks the config for obvious mistakes.
func (c *Config) Validate() error {
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port %d is out of range", c.Server.Port)
	}
	if c.Server.DataDir == "" {
		return errors.New("server.dataDir is empty")
	}
	for _, p := range c.Server.TrustedProxies {
		p = strings.TrimSpace(p)
		if strings.Contains(p, "/") {
			if _, _, err := net.ParseCIDR(p); err != nil {
				return fmt.Errorf("server.trustedProxies: %q is not a valid CIDR", p)
			}
		} else if net.ParseIP(p) == nil {
			return fmt.Errorf("server.trustedProxies: %q is not a valid IP or CIDR", p)
		}
	}
	if c.Server.BaseURL != "" {
		if !strings.HasPrefix(c.Server.BaseURL, "/") {
			return fmt.Errorf("server.baseURL %q must start with /", c.Server.BaseURL)
		}
		c.Server.BaseURL = strings.TrimRight(c.Server.BaseURL, "/")
	}
	switch c.Auth.Mode {
	case AuthLocal, AuthNone:
	default:
		return fmt.Errorf("auth.mode %q must be local or none", c.Auth.Mode)
	}
	if c.Auth.SessionDays < 1 || c.Auth.SessionDays > 3650 {
		return fmt.Errorf("auth.sessionDays %d is out of range (1-3650)", c.Auth.SessionDays)
	}
	if d := c.Trash.TrashRetentionDays(); d < 0 || d > 36500 {
		return fmt.Errorf("trash.retentionDays %d is out of range (0-36500)", d)
	}
	if (c.Auth.Admin.Username == "") != (c.Auth.Admin.Password == "") {
		return errors.New("auth.admin: username and password must be set together")
	}
	for i, s := range c.Sources {
		if s.Name == "" {
			return fmt.Errorf("sources[%d]: name is empty", i)
		}
		if s.Path == "" {
			return fmt.Errorf("sources[%d] (%s): path is empty", i, s.Name)
		}
	}
	return nil
}

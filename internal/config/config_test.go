package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Filer":           "filer",
		"My Files":        "my-files",
		"Holiday photos":  "holiday-photos",
		"  spaced  out  ": "spaced-out",
		"Ø-tur 2026":      "o-tur-2026",
		"Æble/Pære":       "aeble-paere",
		"UPPER_case.name": "upper-case-name",
		"!!!":             "source",
		"":                "source",
		"a--b":            "a-b",
		"日本語":             "source",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssignIDs(t *testing.T) {
	srcs := []Source{{Name: "Files"}, {Name: "files"}, {Name: "FILES!"}, {Name: "Other"}, {Name: "files-2"}}
	AssignIDs(srcs)
	want := []string{"files", "files-2", "files-3", "other", "files-2-2"}
	for i, w := range want {
		if srcs[i].ID != w {
			t.Errorf("sources[%d].ID = %q, want %q", i, srcs[i].ID, w)
		}
	}
}

func TestParseSourceList(t *testing.T) {
	got, err := ParseSourceList("A=/a; B = /b:ro ;")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "A" || got[0].Path != "/a" || got[1].Name != "B" || got[1].Path != "/b" || !got[1].ReadOnly {
		t.Errorf("unexpected parse: %+v", got)
	}
	for _, bad := range []string{"", "nope", "=/x", "x="} {
		if _, err := ParseSourceList(bad); err == nil {
			t.Errorf("ParseSourceList(%q) expected error", bad)
		}
	}
}

func TestPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
server:
  port: 9000
  address: 127.0.0.1
  dataDir: /from/file
sources:
  - name: FileSource
    path: /file/path
    readOnly: true
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Defaults only.
	cfg := Default()
	if cfg.Server.Port != 8080 || cfg.Server.Address != "0.0.0.0" || cfg.Server.DataDir != "./data" {
		t.Fatalf("defaults wrong: %+v", cfg.Server)
	}

	// File overrides defaults.
	if err := LoadFile(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != 9000 || cfg.Server.Address != "127.0.0.1" || cfg.Server.DataDir != "/from/file" {
		t.Fatalf("file not applied: %+v", cfg.Server)
	}
	if len(cfg.Sources) != 1 || cfg.Sources[0].Name != "FileSource" || !cfg.Sources[0].ReadOnly {
		t.Fatalf("file sources not applied: %+v", cfg.Sources)
	}

	// Env overrides file (only the fields that are set).
	env := map[string]string{"FOLDSTOW_PORT": "9100", "FOLDSTOW_SOURCES": "EnvSource=/env/path"}
	envOv, err := FromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	envOv.Apply(cfg)
	if cfg.Server.Port != 9100 {
		t.Errorf("env port not applied: %d", cfg.Server.Port)
	}
	if cfg.Server.Address != "127.0.0.1" {
		t.Errorf("env should not touch address: %q", cfg.Server.Address)
	}
	if len(cfg.Sources) != 1 || cfg.Sources[0].Name != "EnvSource" {
		t.Errorf("env sources not applied: %+v", cfg.Sources)
	}

	// Flags override env.
	port := 9200
	addr := "::1"
	flagOv := Overrides{Port: &port, Address: &addr, Sources: []Source{{Name: "Flag", Path: "/flag"}}}
	flagOv.Apply(cfg)
	if cfg.Server.Port != 9200 || cfg.Server.Address != "::1" || cfg.Server.DataDir != "/from/file" {
		t.Errorf("flags not applied correctly: %+v", cfg.Server)
	}
	if len(cfg.Sources) != 1 || cfg.Sources[0].Name != "Flag" {
		t.Errorf("flag sources not applied: %+v", cfg.Sources)
	}

	// Auth from file, env overrides.
	if cfg.Auth.Mode != "local" || cfg.Auth.SessionDays != 30 {
		t.Errorf("auth defaults: %+v", cfg.Auth)
	}
	authOv, _ := FromEnv(func(k string) string {
		return map[string]string{"FOLDSTOW_AUTH_MODE": "none", "FOLDSTOW_ADMIN_USER": "root", "FOLDSTOW_ADMIN_PASSWORD": "secret123"}[k]
	})
	authOv.Apply(cfg)
	if cfg.Auth.Mode != "none" || cfg.Auth.Admin.Username != "root" || cfg.Auth.Admin.Password != "secret123" {
		t.Errorf("auth env not applied: %+v", cfg.Auth)
	}

	// Bad env values are errors.
	if _, err := FromEnv(func(k string) string {
		if k == "FOLDSTOW_PORT" {
			return "abc"
		}
		return ""
	}); err == nil {
		t.Error("expected error for bad FOLDSTOW_PORT")
	}
}

func TestLoadFileUnknownField(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("server:\n  prot: 1\n"), 0o644)
	if err := LoadFile(p, Default()); err == nil {
		t.Error("expected error for unknown field")
	}
}

func TestLoadEmptyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte(""), 0o644)
	cfg := Default()
	if err := LoadFile(p, cfg); err != nil {
		t.Fatalf("empty file should be fine: %v", err)
	}
	if cfg.Server.Port != 8080 {
		t.Error("defaults lost")
	}
}

func TestValidate(t *testing.T) {
	cfg := Default()
	cfg.Server.BaseURL = "/foldstow/"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "/foldstow" {
		t.Errorf("baseURL not trimmed: %q", cfg.Server.BaseURL)
	}
	cfg.Server.BaseURL = "foldstow"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for baseURL without leading slash")
	}
	cfg = Default()
	cfg.Sources = []Source{{Name: "x"}}
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for source without path")
	}
	cfg = Default()
	cfg.Auth.Mode = "ldap"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for unknown auth mode")
	}
	cfg = Default()
	cfg.Auth.Admin.Username = "admin"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for admin username without password")
	}
}

func TestTrashConfig(t *testing.T) {
	cfg := Default()
	if !cfg.Trash.TrashEnabled() || cfg.Trash.TrashRetentionDays() != 30 {
		t.Errorf("trash defaults: enabled=%v days=%d", cfg.Trash.TrashEnabled(), cfg.Trash.TrashRetentionDays())
	}
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("trash:\n  enabled: false\n  retentionDays: 0\n"), 0o644)
	if err := LoadFile(p, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Trash.TrashEnabled() || cfg.Trash.TrashRetentionDays() != 0 {
		t.Errorf("trash from file: enabled=%v days=%d", cfg.Trash.TrashEnabled(), cfg.Trash.TrashRetentionDays())
	}
	ov, err := FromEnv(func(k string) string {
		if k == "FOLDSTOW_TRASH_DAYS" {
			return "7"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	ov.Apply(cfg)
	if cfg.Trash.TrashRetentionDays() != 7 {
		t.Errorf("env trash days: %d", cfg.Trash.TrashRetentionDays())
	}
	if _, err := FromEnv(func(k string) string {
		if k == "FOLDSTOW_TRASH_DAYS" {
			return "-1"
		}
		return ""
	}); err == nil {
		t.Error("negative FOLDSTOW_TRASH_DAYS should fail")
	}
	if err := cfg.Validate(); err != nil {
		t.Error(err)
	}
}

func TestLoadAuthSection(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("auth:\n  mode: none\n  sessionDays: 7\n  admin:\n    username: boss\n    password: pw12345678\n"), 0o644)
	cfg := Default()
	if err := LoadFile(p, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.Mode != "none" || cfg.Auth.SessionDays != 7 || cfg.Auth.Admin.Username != "boss" || cfg.Auth.Admin.Password != "pw12345678" {
		t.Errorf("auth section: %+v", cfg.Auth)
	}
}

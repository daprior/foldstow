package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrustedProxiesAndPublicSetup(t *testing.T) {
	cfg := Default()
	if len(cfg.Server.TrustedProxies) != 0 || cfg.Auth.AllowPublicSetup {
		t.Fatal("defaults: no trusted proxies, setup restricted")
	}
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("server:\n  trustedProxies: [\"10.0.0.0/8\", \"127.0.0.1\"]\nauth:\n  allowPublicSetup: true\n"), 0o644)
	if err := LoadFile(p, cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Server.TrustedProxies) != 2 || !cfg.Auth.AllowPublicSetup {
		t.Errorf("file: %+v %+v", cfg.Server.TrustedProxies, cfg.Auth.AllowPublicSetup)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	ov, err := FromEnv(func(k string) string {
		return map[string]string{"FOLDSTOW_TRUSTED_PROXIES": " 192.168.0.0/16 ,172.17.0.1", "FOLDSTOW_ALLOW_PUBLIC_SETUP": "0"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	ov.Apply(cfg)
	if len(cfg.Server.TrustedProxies) != 2 || cfg.Server.TrustedProxies[0] != "192.168.0.0/16" || cfg.Auth.AllowPublicSetup {
		t.Errorf("env: %+v %v", cfg.Server.TrustedProxies, cfg.Auth.AllowPublicSetup)
	}
	if _, err := FromEnv(func(k string) string {
		if k == "FOLDSTOW_ALLOW_PUBLIC_SETUP" {
			return "maybe"
		}
		return ""
	}); err == nil {
		t.Error("bad boolean should fail")
	}
	cfg.Server.TrustedProxies = []string{"not-a-cidr"}
	if err := cfg.Validate(); err == nil {
		t.Error("invalid trusted proxy should fail validation")
	}
}

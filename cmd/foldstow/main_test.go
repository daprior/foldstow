package main

import (
	"os"
	"strings"
	"testing"
)

func TestVersionAndHelp(t *testing.T) {
	devnull, _ := os.Open(os.DevNull)
	defer devnull.Close()
	if err := run([]string{"version"}, func(string) string { return "" }, devnull, devnull); err != nil {
		t.Error(err)
	}
	if err := run([]string{"help"}, func(string) string { return "" }, devnull, devnull); err != nil {
		t.Error(err)
	}
	if err := run([]string{"bogus"}, func(string) string { return "" }, devnull, devnull); err == nil {
		t.Error("unknown command should fail")
	}
}

func TestServeWithoutSourcesIsFriendly(t *testing.T) {
	if _, err := os.Stat("/files"); err == nil {
		t.Skip("/files exists on this machine")
	}
	devnull, _ := os.Open(os.DevNull)
	defer devnull.Close()
	err := run([]string{"serve", "--port", "0"}, func(string) string { return "" }, devnull, devnull)
	if err == nil || !strings.Contains(err.Error(), "--source") {
		t.Errorf("expected friendly --source error, got %v", err)
	}
	// Bad flag values are reported.
	err = run([]string{"serve", "--source", "nonsense"}, func(string) string { return "" }, devnull, devnull)
	if err == nil {
		t.Error("expected error for malformed --source")
	}
	// Env precedence: FOLDSTOW_PORT invalid is an error even with a source.
	err = run([]string{"serve", "--source", "X=" + t.TempDir()}, func(k string) string {
		if k == "FOLDSTOW_PORT" {
			return "nope"
		}
		return ""
	}, devnull, devnull)
	if err == nil || !strings.Contains(err.Error(), "FOLDSTOW_PORT") {
		t.Errorf("expected FOLDSTOW_PORT error, got %v", err)
	}
}

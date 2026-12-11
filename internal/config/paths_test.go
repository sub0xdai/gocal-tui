package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPathsAndOverrides(t *testing.T) {
	tmp := t.TempDir()
	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("GOCAL_CREDENTIALS_PATH", "")

	paths, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if paths.ConfigDir != filepath.Join(cfgHome, appName) {
		t.Fatalf("ConfigDir = %q", paths.ConfigDir)
	}
	if paths.DataDir != filepath.Join(dataHome, appName) {
		t.Fatalf("DataDir = %q", paths.DataDir)
	}
	if paths.ConfigPath != filepath.Join(cfgHome, appName, "config.json") {
		t.Fatalf("ConfigPath = %q", paths.ConfigPath)
	}
	if paths.CachePath != filepath.Join(dataHome, appName, "cache.db") {
		t.Fatalf("CachePath = %q", paths.CachePath)
	}

	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, dir := range []string{paths.ConfigDir, paths.DataDir} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected dir %q to exist: %v", dir, err)
		}
	}

	customCreds := filepath.Join(tmp, "custom.json")
	t.Setenv("GOCAL_CREDENTIALS_PATH", customCreds)
	paths, err = Load()
	if err != nil {
		t.Fatalf("Load with override: %v", err)
	}
	if paths.CredentialsPath != customCreds {
		t.Fatalf("CredentialsPath = %q, want %q", paths.CredentialsPath, customCreds)
	}
}

func TestSettingsLoadSaveAndEnvOverride(t *testing.T) {
	t.Setenv("GOCAL_THEME", "")
	t.Setenv("GOCAL_TASKS_FILE", "")
	t.Setenv("GOCAL_EDITOR", "")
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gocal-tui", "config.json")

	s, err := LoadSettings(cfgPath)
	if err != nil {
		t.Fatalf("LoadSettings missing: %v", err)
	}
	if s.Theme != "" {
		t.Fatalf("expected empty theme, got %q", s.Theme)
	}

	want := Settings{
		Theme:    "gruvbox",
		TodoFile: "/tmp/todo.txt",
		Editor:   "nvim",
	}
	if err := SaveSettings(cfgPath, want); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	s, err = LoadSettings(cfgPath)
	if err != nil {
		t.Fatalf("LoadSettings saved: %v", err)
	}
	if s != want {
		t.Fatalf("Settings = %+v, want %+v", s, want)
	}

	t.Setenv("GOCAL_THEME", "nord")
	t.Setenv("GOCAL_TASKS_FILE", "/tmp/other.txt")
	t.Setenv("GOCAL_EDITOR", "hx")
	s, err = LoadSettings(cfgPath)
	if err != nil {
		t.Fatalf("LoadSettings env: %v", err)
	}
	if s.Theme != "nord" || s.TodoFile != "/tmp/other.txt" || s.Editor != "hx" {
		t.Fatalf("env overrides = %+v", s)
	}

	t.Setenv("GOCAL_THEME", "")
	if err := os.WriteFile(cfgPath, []byte("{bad json"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	if _, err := LoadSettings(cfgPath); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("expected ErrInvalidSettings, got %v", err)
	}
	if err := SaveSettings("", Settings{Theme: "nord"}); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("expected ErrInvalidSettings for empty path, got %v", err)
	}
}

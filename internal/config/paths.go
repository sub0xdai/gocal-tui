package config

import (
	"fmt"
	"os"
	"path/filepath"
)

const appName = "gocal-tui"

type Paths struct {
	ConfigDir       string
	DataDir         string
	ConfigPath      string
	CredentialsPath string
	TokenPath       string
	CachePath       string
}

func Load() (Paths, error) {
	configHome, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, fmt.Errorf("resolve config dir: %w", err)
	}
	dataHome, err := xdgDataHome()
	if err != nil {
		return Paths{}, err
	}
	configDir := filepath.Join(configHome, appName)
	dataDir := filepath.Join(dataHome, appName)
	paths := Paths{
		ConfigDir:       configDir,
		DataDir:         dataDir,
		ConfigPath:      filepath.Join(configDir, "config.json"),
		CredentialsPath: filepath.Join(configDir, "credentials.json"),
		TokenPath:       filepath.Join(configDir, "token.json"),
		CachePath:       filepath.Join(dataDir, "cache.db"),
	}
	if override := os.Getenv("GOCAL_CREDENTIALS_PATH"); override != "" {
		paths.CredentialsPath = override
	}
	return paths, nil
}

func (p Paths) EnsureDirs() error {
	for _, dir := range []string{p.ConfigDir, p.DataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

func xdgDataHome() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share"), nil
}

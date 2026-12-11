package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrInvalidSettings = errors.New("config: invalid settings")

type Settings struct {
	Theme    string `json:"theme,omitempty"`
	TodoFile string `json:"todo_file,omitempty"`
	Editor   string `json:"editor,omitempty"`
}

func LoadSettings(path string) (Settings, error) {
	var s Settings
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return Settings{}, fmt.Errorf("read settings: %w", err)
		}
		if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &s); err != nil {
				return Settings{}, fmt.Errorf("%w: %v", ErrInvalidSettings, err)
			}
		}
	}
	if override := strings.TrimSpace(os.Getenv("GOCAL_THEME")); override != "" {
		s.Theme = override
	}
	if override := strings.TrimSpace(os.Getenv("GOCAL_TASKS_FILE")); override != "" {
		s.TodoFile = override
	}
	if override := strings.TrimSpace(os.Getenv("GOCAL_EDITOR")); override != "" {
		s.Editor = override
	}
	return s, nil
}

func SaveSettings(path string, s Settings) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: empty path", ErrInvalidSettings)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create settings dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp settings: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp settings: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp settings: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename settings: %w", err)
	}
	return nil
}

package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
)

var (
	ErrNoLink    = errors.New("tui: event has no meeting or calendar link")
	ErrEmptyEdit = errors.New("tui: editor command is empty")
)

func resolveEditor(configured string) string {
	for _, candidate := range []string{
		strings.TrimSpace(configured),
		strings.TrimSpace(os.Getenv("VISUAL")),
		strings.TrimSpace(os.Getenv("EDITOR")),
	} {
		if candidate != "" {
			return candidate
		}
	}
	return "nvim"
}

func openNotesInEditorCmd(ev model.Event, editor string) (tea.Cmd, error) {
	parts := strings.Fields(resolveEditor(editor))
	if len(parts) == 0 {
		return nil, ErrEmptyEdit
	}
	tmp, err := os.CreateTemp("", "gocal-note-*.md")
	if err != nil {
		return nil, fmt.Errorf("create temp note: %w", err)
	}
	path := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("chmod temp note: %w", err)
	}
	content := ev.Description
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write temp note: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close temp note: %w", err)
	}
	args := append(parts[1:], path)
	c := exec.Command(parts[0], args...)
	return tea.ExecProcess(c, func(execErr error) tea.Msg {
		return editorDoneMsg{prev: ev, path: path, err: execErr}
	}), nil
}

func eventOpenURL(ev model.Event) (string, error) {
	if link := strings.TrimSpace(ev.MeetingLink); link != "" {
		return link, nil
	}
	if link := strings.TrimSpace(ev.HTMLLink); link != "" {
		return link, nil
	}
	return "", ErrNoLink
}

func openURLDefault(url string) error {
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	return exec.Command(bin, url).Start()
}

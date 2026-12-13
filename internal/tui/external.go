package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sub0xdai/gocal-tui/internal/eventdoc"
	"github.com/sub0xdai/gocal-tui/internal/model"
)

var (
	ErrNoLink         = errors.New("tui: event has no meeting or calendar link")
	ErrEmptyEdit      = errors.New("tui: editor command is empty")
	ErrHostNvimClosed = errors.New("tui: host nvim server closed before edit finished")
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

func isNvimCommand(bin string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(bin)))
	return base == "nvim" || base == "nvim.exe"
}

func supportsPlusLine(bin string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(bin)))
	switch base {
	case "nvim", "nvim.exe", "vim", "vi", "nano", "hx":
		return true
	default:
		return false
	}
}

func hostNvimServer(editor string) string {
	if strings.TrimSpace(os.Getenv("GOCAL_NVIM_NEST")) == "1" {
		return ""
	}
	server := strings.TrimSpace(os.Getenv("NVIM"))
	if server == "" {
		return ""
	}
	parts := strings.Fields(resolveEditor(editor))
	if len(parts) == 0 || !isNvimCommand(parts[0]) {
		return ""
	}
	return server
}

func EditTextInEditor(ctx context.Context, initial, configured string) (string, error) {
	parts := strings.Fields(resolveEditor(configured))
	if len(parts) == 0 {
		return "", ErrEmptyEdit
	}
	dir, path, err := writePrivateTempDoc(initial)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	if server := hostNvimServer(configured); server != "" {
		donePath := filepath.Join(dir, "done")
		if err := remoteNvimEdit(ctx, parts[0], server, path, donePath, "event", 0); err != nil {
			return "", err
		}
	} else {
		c := exec.CommandContext(ctx, parts[0], append(parts[1:], path)...)
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return "", err
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func openEventInEditorCmd(
	ctx context.Context,
	ev model.Event,
	editor string,
) (tea.Cmd, bool, error) {
	parts := strings.Fields(resolveEditor(editor))
	if len(parts) == 0 {
		return nil, false, ErrEmptyEdit
	}
	dir, path, err := writePrivateTempDoc(eventdoc.Encode(ev, time.Local))
	if err != nil {
		return nil, false, err
	}
	if server := hostNvimServer(editor); server != "" {
		donePath := filepath.Join(dir, "done")
		cmd := func() tea.Msg {
			editErr := remoteNvimEdit(ctx, parts[0], server, path, donePath, "event", 0)
			return editorDoneMsg{prev: ev, path: path, cleanupDir: dir, err: editErr}
		}
		return cmd, true, nil
	}
	args := append(parts[1:], path)
	c := exec.Command(parts[0], args...)
	return tea.ExecProcess(c, func(execErr error) tea.Msg {
		return editorDoneMsg{prev: ev, path: path, cleanupDir: dir, err: execErr}
	}), false, nil
}

func openFileAtLineCmd(
	ctx context.Context,
	path string,
	line int,
	editor string,
) (tea.Cmd, bool, error) {
	parts := strings.Fields(resolveEditor(editor))
	if len(parts) == 0 || strings.TrimSpace(path) == "" {
		return nil, false, ErrEmptyEdit
	}
	if server := hostNvimServer(editor); server != "" {
		dir, err := os.MkdirTemp("", "gocal-todo-edit-*")
		if err != nil {
			return nil, false, fmt.Errorf("create sentinel dir: %w", err)
		}
		donePath := filepath.Join(dir, "done")
		cmd := func() tea.Msg {
			defer func() { _ = os.RemoveAll(dir) }()
			editErr := remoteNvimEdit(ctx, parts[0], server, path, donePath, "todo", line)
			return todoEditorDoneMsg{err: editErr}
		}
		return cmd, true, nil
	}
	args := append([]string(nil), parts[1:]...)
	if line > 0 && supportsPlusLine(parts[0]) {
		args = append(args, fmt.Sprintf("+%d", line))
	}
	args = append(args, path)
	c := exec.Command(parts[0], args...)
	return tea.ExecProcess(c, func(execErr error) tea.Msg {
		return todoEditorDoneMsg{err: execErr}
	}), false, nil
}

func writePrivateTempDoc(content string) (string, string, error) {
	dir, err := os.MkdirTemp("", "gocal-edit-*")
	if err != nil {
		return "", "", fmt.Errorf("create temp dir: %w", err)
	}
	path := filepath.Join(dir, "event.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", "", fmt.Errorf("write temp event: %w", err)
	}
	return dir, path, nil
}

func buildNvimRemoteExpr(path, donePath, kind string, line int) string {
	lua := fmt.Sprintf(
		`(function()`+
			` local p,d,l,k=%q,%q,%d,%q`+
			` local ok,g=pcall(require,"gocal")`+
			` if ok and type(g._open_edit)=="function" then`+
			` g._open_edit({path=p,done=d,line=l,kind=k}) return "ok" end`+
			` vim.cmd("stopinsert")`+
			` vim.cmd("tabedit "..vim.fn.fnameescape(p))`+
			` local w=vim.api.nvim_get_current_win()`+
			` local b=vim.api.nvim_get_current_buf()`+
			` if l>0 then pcall(vim.api.nvim_win_set_cursor,w,{l,0}) end`+
			` if k=="event" then vim.bo[b].bufhidden="wipe" end`+
			` local grp=vim.api.nvim_create_augroup("GocalEdit_"..b.."_"..w,{clear=true})`+
			` local fin=false`+
			` local function done() if fin then return end fin=true`+
			` pcall(vim.api.nvim_del_augroup_by_id,grp)`+
			` local f=io.open(d,"w") if f then f:write("done\n") f:close() end end`+
			` vim.api.nvim_create_autocmd("BufWipeout",{group=grp,buffer=b,once=true,callback=done})`+
			` vim.api.nvim_create_autocmd("WinClosed",{group=grp,pattern=tostring(w),once=true,`+
			`callback=done})`+
			` vim.api.nvim_create_autocmd("VimLeavePre",{group=grp,once=true,callback=done})`+
			` return "ok" end)()`,
		path,
		donePath,
		line,
		kind,
	)
	escaped := strings.ReplaceAll(lua, "'", "''")
	return "luaeval('" + escaped + "')"
}

func remoteNvimEdit(
	ctx context.Context,
	nvimBin, server, path, donePath, kind string,
	line int,
) error {
	expr := buildNvimRemoteExpr(path, donePath, kind, line)
	out, err := exec.CommandContext(
		ctx,
		nvimBin,
		"--server",
		server,
		"--remote-expr",
		expr,
	).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("host nvim: %s: %w", msg, err)
		}
		return fmt.Errorf("host nvim: %w", err)
	}
	return waitForSentinel(ctx, server, donePath)
}

func waitForSentinel(ctx context.Context, server, donePath string) error {
	watchSocket := server != "" && filepath.IsAbs(server)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(donePath); err == nil {
			return nil
		}
		if watchSocket {
			if _, err := os.Stat(server); errors.Is(err, os.ErrNotExist) {
				return ErrHostNvimClosed
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func fileWatchFingerprint(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintf(&b, "%s:missing;", p)
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", p, info.ModTime().UnixNano(), info.Size())
	}
	return b.String()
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

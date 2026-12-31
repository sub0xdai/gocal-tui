# gocal-tui

A fast, standalone local-first terminal calendar and CLI written in Go, with optional Google Calendar sync.

Works 100% locally out of the box backed by SQLite, compiles to a single zero-CGO binary, and syncs with Google Calendar whenever you choose to connect an account.

## Screenshots

### Agenda View
![Agenda View](docs/screenshots/agenda.png)

### Week View & Natural-Language Composer
![Week View](docs/screenshots/week.png)

### Month View
![Month View](docs/screenshots/month.png)

## Install

### Quick install (Linux & macOS)

```sh
curl -fsSL https://raw.githubusercontent.com/sub0xdai/gocal-tui/master/install.sh | bash
```

Installs the prebuilt `gocal` binary to `~/.local/bin` (override with `GOCAL_INSTALL_DIR=/usr/local/bin` or pin a release with `GOCAL_VERSION=v0.1.0`).

### Build from source

Requires Go 1.23+.

```sh
go install github.com/sub0xdai/gocal-tui/cmd/gocal@latest
```

Or build locally:

```sh
go build -o bin/gocal ./cmd/gocal
```

## Optional: Google Calendar Sync

`gocal` works out of the box as a standalone local calendar with zero setup.
Prebuilt release binaries include embedded Desktop OAuth credentials, so connecting Google Calendar is a single command:

```sh
gocal auth
gocal auth --email you@example.com
gocal auth --no-browser
```

This uses OAuth2 loopback + PKCE (`S256`) with `prompt=select_account consent`, opens Google Sign-In in your browser (with a fallback URL printed to the terminal), and saves the token to `~/.config/gocal-tui/token.json` (`0600`).
Refreshed tokens are written back automatically.

<details>
<summary>Using your own Google Cloud OAuth credentials (optional)</summary>

If you built from source or prefer your own OAuth client:

1. Open the Google Cloud Console and enable the **Google Calendar API**.
2. Go to **APIs & Services -> Credentials -> Create Credentials -> OAuth client ID**.
3. Choose **Desktop app** and download the JSON file.
4. Import the downloaded file and sign in:

```sh
gocal auth --credentials ~/Downloads/client_secret_*.json
```

Or save it to `~/.config/gocal-tui/credentials.json` (or set `GOCAL_CREDENTIALS_PATH`) - runtime credentials always override embedded credentials.

For custom distribution builds with embedded credentials:

```sh
go build -ldflags \
  "-X github.com/sub0xdai/gocal-tui/internal/auth.defaultClientID=<CLIENT_ID> \
   -X github.com/sub0xdai/gocal-tui/internal/auth.defaultClientSecret=<CLIENT_SECRET>" \
  -o bin/gocal ./cmd/gocal
```

</details>

## CLI Usage

```sh
# Launch the interactive TUI (default)
gocal
gocal --view week --date 2026-12-15
gocal --view day --backlog

# Run OAuth2 login
gocal auth

# Sync Google Calendar into the local cache
gocal sync
gocal sync --full

# List cached calendars
gocal list

# Print upcoming events (defaults to today through +7 days; syncs if cache is >15m old)
gocal agenda
gocal agenda 2026-12-10 2026-12-15
gocal agenda today +3d
gocal agenda --offline
gocal agenda today --format json
gocal agenda today --format markdown

# Print current or next upcoming event (fast local SQLite read for statuslines/tmux)
gocal next
gocal next --short
gocal next --json

# Quick-add (with date/time -> calendar; without -> Backlog), inspect, edit, complete, open, or delete
gocal quick "Lunch with Alex tomorrow at 12:30 @Cafe p1 #work // bring slides"
gocal quick "Standup every monday 9am @Zoom #work"
gocal quick "Pay rent monthly until 2027-06-01"
gocal quick "Build a honeypot p1 #sec"
gocal quick --calendar zettelkasten --local --session --tag zk --tag zkt "Ship parser"
gocal backlog --markdown
gocal show <item-id> --markdown
gocal edit <item-id>
gocal done <item-id>
gocal open <item-id> --print
gocal delete <item-id>
gocal delete <item-id> --series
```

Supported date arguments for `agenda`: `today`, `tomorrow`, `+Nd` (e.g. `+14d`), `YYYY-MM-DD`, and `RFC3339`.

## Interactive TUI

Launching `gocal` opens immediately from the local SQLite database and runs a non-blocking background sync. Scheduled events and unscheduled Backlog tasks share one unified item model. If you are offline or unauthenticated, you can still add (`a`), edit (`e` / `E`), toggle done (`x`), schedule (`b`), and delete (`d`) items locally — scheduled changes are queued in `pending_ops`, showing `<N> pending` in the status bar until the next sync flushes them to Google Calendar.

### Keybindings

| Key | Action |
|---|---|
| `j` / `k` or `↓` / `↑` | Move selection down / up |
| `gg` / `G` | Jump to first / last event |
| `gx` | Open selected event's meeting link (or Google Calendar link) |
| `h` / `l` or `←` / `→` | Previous / next day (Agenda), week (Week), or month (Month) |
| `1` / `2` / `3` | Switch between Agenda, Week, and Month views |
| `t` | Jump to today |
| `/` | Filter visible events (supports `#tag` and `p1`/`p2`/`p3`) |
| `:` | Command line (`:add`, `:backlog`, `:edit`, `:open`, `:theme`, `:sync`, `:today`, `:q`) |
| `a` / `n` | Quick-add in plain English (with date/time -> calendar; without -> Backlog) |
| `e` / `Enter` | Edit selected item inline in plain English (`Ctrl+E` inside composer opens Neovim) |
| `E` | Open selected item directly in `$EDITOR`/`nvim` (YAML frontmatter + Markdown notes) |
| `x` | Toggle completed on any item (scheduled or Backlog) |
| `s` / `Tab` | Toggle Backlog pane in `1 DAY` view / switch focus between Calendar and Backlog |
| `b` | In Backlog pane: schedule item onto the calendar in place |
| `d` | Delete selected event (`y` to confirm; on recurring items: `o`/`y` for occurrence, `s` for entire series) |
| `T` | Select color theme (`terminal`, `koda`, `brutalist`, `catppuccin`, `gruvbox`, `tokyo-night`, `nord`, `rose-pine`, `solarized-light`) |
| `r` | Force background sync |
| `?` | Open plain-English help guide |
| `q` / `Ctrl+c` | Quit |

Adding (`a`) and editing (`e`) use a single-line natural-language composer docked at the bottom so your calendar stays visible above it.
Example: `Lunch tomorrow 12:30-13:30 @Cafe p1 #work // bring slides` or `Standup every mon,wed,fri 9am until 2027-06-01` (omit the date/time to add to `BACKLOG`).
Press `Ctrl+E` inside the edit composer - or `E` directly - to open the full YAML+Markdown document in Neovim.
Create, edit, and delete update the local cache optimistically and roll back with an error in the status bar if the API call fails.

## Neovim Integration

This repository is also a zero-dependency Neovim plugin (`lua/gocal/`, `plugin/gocal.lua`). Install with `lazy.nvim`:

```lua
{
  "sub0xdai/gocal-tui",
  main = "gocal",
  build = "go install ./cmd/gocal",
  opts = {
    keymaps = true, -- <leader>cc toggle, <leader>cq quick, <leader>ca agenda, <leader>cp pick, <leader>cb block
  },
}
```

### Commands

| Command | Action |
|---|---|
| `:Gocal [day\|week\|month] [date]` | Toggle floating `gocal` window (auto-detects `YYYY-MM-DD` from current buffer name) |
| `:GocalSplit [day\|week\|month]` | Toggle `gocal` in a horizontal split |
| `:GocalQuick [text]` | Quick-add a scheduled or backlog item in plain English |
| `:GocalAgenda [start] [end]` | Insert Markdown agenda at cursor in the current buffer |
| `:GocalBacklog` | Insert unscheduled backlog checklist at cursor in the current buffer |
| `:GocalNext` | Show current or next upcoming event |
| `:GocalPick [start] [end]` | Pick an upcoming event via `vim.ui.select` (open, link, insert, delete) |
| `:'<,'>GocalBlock` | Send current line or visual selection to `:GocalQuick` |

### Host-Neovim Editing (`$NVIM`)

When `gocal` runs inside a Neovim terminal (float or split), pressing `E` (or `Ctrl+E` inside the `e` edit composer) detects `$NVIM` and opens the YAML+Markdown buffer directly in the host Neovim instance instead of spawning a nested `nvim`. When `gocal.nvim` is loaded, the floating `gocal` window hides during editing and re-opens automatically when you `:wq`. Set `GOCAL_NVIM_NEST=1` to force nested editing.

### Statusline & Telescope

- **lualine**: add `require("gocal").lualine()` to `sections.lualine_x`.
- **Custom statusline**: call `require("gocal").statusline()`.
- **Telescope**: `require("telescope").load_extension("gocal")` then `:Telescope gocal`.

## Files & Environment Variables

| Path / Variable | Purpose |
|---|---|
| `~/.config/gocal-tui/config.json` | Persisted theme preference |
| `~/.config/gocal-tui/credentials.json` | Google OAuth2 Desktop client JSON |
| `~/.config/gocal-tui/token.json` | Stored OAuth2 token (`0600`) |
| `~/.local/share/gocal-tui/cache.db` | Local SQLite cache (WAL mode) |
| `GOCAL_THEME` | Override TUI theme ID (also `--theme` CLI flag) |
| `GOCAL_TASKS_FILE` | Legacy `todo.txt` path for one-time import into SQLite backlog |
| `GOCAL_EDITOR` | Override external editor (falls back to `$VISUAL`, `$EDITOR`, `nvim`) |
| `GOCAL_NVIM_NEST` | Set to `1` to disable host-Neovim (`$NVIM`) remote buffer handoff |
| `GOCAL_CREDENTIALS_PATH` | Override path to `credentials.json` |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Override XDG config and data base directories |

## Development

```sh
go build ./... && go vet ./... && go test ./...
```

Architecture layering and policy rules are enforced in [internal/policy/policy_test.go](internal/policy/policy_test.go).

## Support & Privacy

- Website: https://gocal.dev
- Privacy Policy: https://gocal.dev/privacy.html
- Support: support@gocal.dev or [GitHub Issues](https://github.com/sub0xdai/gocal-tui/issues)

## License

[MIT](LICENSE)

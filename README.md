# gocal-tui

A fast, standalone local-first terminal calendar and CLI written in Go, with optional Google Calendar sync.

Works 100% locally out of the box backed by SQLite, compiles to a single zero-CGO binary, and syncs incrementally with Google Calendar whenever you choose to connect an account.

## Screenshots

### Agenda View
![Agenda View](docs/screenshots/agenda.png)

### Week View & Natural-Language Composer
![Week View](docs/screenshots/week.png)

### Month View
![Month View](docs/screenshots/month.png)

## Build

Requires Go 1.23+.

```sh
go build -o bin/gocal ./cmd/gocal
```

For distribution builds with embedded Google Desktop OAuth credentials (so end users do not need a `credentials.json` file):

```sh
go build -ldflags \
  "-X github.com/sub0xdai/gocal-tui/internal/auth.defaultClientID=<CLIENT_ID> \
   -X github.com/sub0xdai/gocal-tui/internal/auth.defaultClientSecret=<CLIENT_SECRET>" \
  -o bin/gocal ./cmd/gocal
```

If `~/.config/gocal-tui/credentials.json` (or `GOCAL_CREDENTIALS_PATH`) is present at runtime, it overrides the embedded credentials.

Optionally install it to your `PATH`:

```sh
go install ./cmd/gocal
```

## Optional: Google Calendar Sync

`gocal` works out of the box as a standalone local calendar with zero setup. To connect Google Calendar sync:

1. Open the Google Cloud Console and enable the **Google Calendar API**.
2. Go to **APIs & Services → Credentials → Create Credentials → OAuth client ID**.
3. Choose **Desktop app** and download the JSON file.
4. Import the downloaded file and sign in (opens Google Sign-In in your browser automatically):

```sh
gocal auth --credentials ~/Downloads/client_secret_*.json
```

Or save it manually to `~/.config/gocal-tui/credentials.json` (or set `GOCAL_CREDENTIALS_PATH`) and run:

```sh
gocal auth
gocal auth --email you@example.com
gocal auth --no-browser
```

This uses OAuth2 loopback + PKCE (`S256`) with `prompt=select_account consent`, opens Google Sign-In in your default browser (with a fallback URL printed to the terminal), and saves the token to `~/.config/gocal-tui/token.json` (`0600`). Refreshed tokens are written back automatically. If `credentials.json` is present and you haven't signed in yet, running `gocal` or `gocal sync` kicks straight into Google Sign-In.

## CLI Usage

```sh
# Launch the interactive TUI (default)
gocal

# Run OAuth2 login
gocal auth

# Sync Google Calendar into the local SQLite cache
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

# Quick-add an event using natural language
gocal quick "Lunch with Alex tomorrow at 12:30 @Cafe p1 #work // bring slides"
gocal quick "Dentist Friday 3pm" --calendar primary
```

Supported date arguments for `agenda`: `today`, `tomorrow`, `+Nd` (e.g. `+14d`), `YYYY-MM-DD`, and `RFC3339`.

## Interactive TUI

Launching `gocal` opens immediately from the local SQLite database and runs a non-blocking background sync. If you are offline or unauthenticated, you can still add (`a`), edit (`e`), add notes (`N`), and delete (`d`) events locally — changes are saved immediately to SQLite and queued in `pending_ops`, showing `<N> pending` in the status bar until the next sync flushes them to Google Calendar.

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
| `:` | Command line (`:add`, `:todo <task>`, `:tasks`, `:edit`, `:open`, `:theme`, `:sync`, `:q`) |
| `a` / `n` | Add event in plain English (bottom-docked composer with live preview) |
| `e` | Edit selected event inline in one line |
| `N` / `E` | Inline note (`N`) or edit full multiline notes in `$EDITOR`/`nvim` (`E`) |
| `s` / `Tab` | Toggle `todo.txt` task rail in `1 DAY` view / switch focus between Events and Tasks |
| `x` / `b` | In Tasks pane: mark task done (`x`) or time-block onto calendar (`b`) |
| `d` | Delete selected event (`y` to confirm) |
| `T` | Select color theme (`terminal`, `brutalist`, `catppuccin`, `gruvbox`, `tokyo-night`, `nord`, `rose-pine`, `solarized-light`) |
| `r` | Force background sync |
| `?` | Open plain-English help guide |
| `q` / `Ctrl+c` | Quit |

Adding (`a`) and editing (`e`) use a single-line natural-language composer docked at the bottom so your calendar stays visible above it. Example: `Lunch tomorrow 12:30-13:30 @Cafe p1 #work // bring slides`. Create, edit, and delete update the local cache optimistically and roll back with an error in the status bar if the API call fails.

## Files & Environment Variables

| Path / Variable | Purpose |
|---|---|
| `~/.config/gocal-tui/config.json` | Persisted theme preference |
| `~/.config/gocal-tui/credentials.json` | Google OAuth2 Desktop client JSON |
| `~/.config/gocal-tui/token.json` | Stored OAuth2 token (`0600`) |
| `~/.local/share/gocal-tui/cache.db` | Local SQLite cache (WAL mode) |
| `GOCAL_THEME` | Override TUI theme ID (also `--theme` CLI flag) |
| `GOCAL_TASKS_FILE` | Override path to `todo.txt` (also `TODO_FILE` / `TODO_DIR`) |
| `GOCAL_EDITOR` | Override external notes editor (falls back to `$VISUAL`, `$EDITOR`, `nvim`) |
| `GOCAL_CREDENTIALS_PATH` | Override path to `credentials.json` |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Override XDG config and data base directories |

## Development

```sh
go build ./... && go vet ./... && go test ./...
```

See [ARCHITECTURE.md](ARCHITECTURE.md) for package layering and design rules, and [prd.md](prd.md) for the product specification.

## License

[MIT](LICENSE)

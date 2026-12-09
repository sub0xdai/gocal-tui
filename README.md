# gocal-tui

A fast, local-first terminal calendar and CLI for Google Calendar written in Go.

Reads from a local SQLite cache on startup, syncs incrementally in the background using Google Calendar `syncToken`s, and compiles to a single zero-CGO binary.

## Build

Requires Go 1.23+.

```sh
go build -o bin/gocal-tui ./cmd/gocal-tui
```

Optionally install it to your `PATH`:

```sh
go install ./cmd/gocal-tui
```

## Google OAuth Setup

1. Open the Google Cloud Console and enable the **Google Calendar API**.
2. Go to **APIs & Services → Credentials → Create Credentials → OAuth client ID**.
3. Choose **Desktop app** and download the JSON file.
4. Import the downloaded file and sign in (opens Google Sign-In in your browser automatically):

```sh
gocal-tui auth --credentials ~/Downloads/client_secret_*.json
```

Or save it manually to `~/.config/gocal-tui/credentials.json` (or set `GOCAL_CREDENTIALS_PATH`) and run:

```sh
gocal-tui auth
gocal-tui auth --email you@example.com
gocal-tui auth --no-browser
```

This uses OAuth2 loopback + PKCE (`S256`) with `prompt=select_account consent`, opens Google Sign-In in your default browser (with a fallback URL printed to the terminal), and saves the token to `~/.config/gocal-tui/token.json` (`0600`). Refreshed tokens are written back automatically. If `credentials.json` is present and you haven't signed in yet, running `gocal-tui` or `gocal-tui sync` kicks straight into Google Sign-In.

## CLI Usage

```sh
# Launch the interactive TUI (default)
gocal-tui

# Run OAuth2 login
gocal-tui auth

# Sync Google Calendar into the local SQLite cache
gocal-tui sync
gocal-tui sync --full

# List cached calendars
gocal-tui list

# Print upcoming events (defaults to today through +7 days; syncs if cache is >15m old)
gocal-tui agenda
gocal-tui agenda 2026-12-10 2026-12-15
gocal-tui agenda today +3d
gocal-tui agenda --offline

# Quick-add an event using natural language
gocal-tui quick "Lunch with Alex tomorrow at 12:30"
gocal-tui quick "Dentist Friday 3pm" --calendar primary
```

Supported date arguments for `agenda`: `today`, `tomorrow`, `+Nd` (e.g. `+14d`), `YYYY-MM-DD`, and `RFC3339`.

## Interactive TUI

Launching `gocal-tui` opens immediately from the local SQLite cache and runs a non-blocking background sync. If you are offline or unauthenticated, the TUI still opens in read-only cache mode.

### Keybindings

| Key | Action |
|---|---|
| `j` / `k` or `↓` / `↑` | Move selection down / up |
| `h` / `l` or `←` / `→` | Previous / next day (Agenda) or week (Week) |
| `1` / `2` | Switch between Agenda and Week views |
| `t` | Jump to today |
| `/` | Filter visible events (`Enter` keeps filter, `Esc` clears) |
| `a` | Quick-add event (natural language) |
| `n` | Create event modal |
| `e` | Edit selected event |
| `d` | Delete selected event (`y` to confirm) |
| `r` | Force background sync |
| `q` / `Ctrl+c` | Quit |

Inside create/edit modals: use `Tab` / `Shift+Tab` to move between fields (`Title`, `Date`, `Start`, `End`, `Location`, `Description`), `Enter` to submit, and `Esc` to cancel. Create, edit, and delete update the local cache optimistically and roll back with an error in the status bar if the API call fails.

## Files & Environment Variables

| Path / Variable | Purpose |
|---|---|
| `~/.config/gocal-tui/credentials.json` | Google OAuth2 Desktop client JSON |
| `~/.config/gocal-tui/token.json` | Stored OAuth2 token (`0600`) |
| `~/.local/share/gocal-tui/cache.db` | Local SQLite cache (WAL mode) |
| `GOCAL_CREDENTIALS_PATH` | Override path to `credentials.json` |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Override XDG config and data base directories |

## Development

```sh
go build ./... && go vet ./... && go test ./...
```

See [ARCHITECTURE.md](ARCHITECTURE.md) for package layering and design rules, and [prd.md](prd.md) for the product specification.

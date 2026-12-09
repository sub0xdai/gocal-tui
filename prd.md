Updated `prd.md` with the `gocal-tui` name, paths, and commands.

```markdown
# Product Requirements Document (PRD): gocal-tui

## 1. Overview
`gocal-tui` is a fast, local-first terminal calendar application and CLI written in Go. It replaces `gcalcli` by providing instant startup via a local SQLite cache, background synchronization with Google Calendar, and an interactive terminal UI built on Bubble Tea v2.

## 2. Goals
- Sub-50ms startup time by reading from a local SQLite cache before syncing.
- Full keyboard-driven navigation with Vim-style keybindings.
- Dual-mode operation: interactive TUI by default, plus scriptable CLI subcommands (`agenda`, `quick`, `list`, `sync`).
- Zero CGO dependencies so `go build` produces a single portable binary.

## 3. Tech Stack
- Language: Go (1.23+)
- TUI Framework: `charm.land/bubbletea/v2` (v2.2+), `charm.land/lipgloss/v2`, `charm.land/bubbles/v2`
- CLI Parser: `github.com/spf13/cobra`
- Google API: `google.golang.org/api/calendar/v3`, `golang.org/x/oauth2/google`
- Local Storage: `modernc.org/sqlite` (pure Go, no CGO)
- Config & Paths: XDG Base Directory standard (`~/.config/gocal-tui/`, `~/.local/share/gocal-tui/`)

## 4. Architecture and Directory Layout
```text
gocal-tui/
├── cmd/
│   └── gocal-tui/
│       └── main.go          # Entry point and Cobra CLI wiring
├── internal/
│   ├── auth/                # OAuth2 loopback server, token load/save/refresh
│   ├── gcal/                # Google Calendar v3 client wrapper & syncToken logic
│   ├── store/               # SQLite schema, migrations, and event queries
│   ├── sync/                # Background sync engine (incremental + full fallback)
│   └── tui/                 # Bubble Tea v2 models, views, keymaps, and styles
│       ├── app.go           # Root model and view router
│       ├── agenda.go        # Agenda list view
│       ├── week.go          # 7-day grid view
│       ├── modal.go         # Create, edit, quick-add, and delete modals
│       └── styles.go        # Monochrome, sharp-edged Lip Gloss styles
├── go.mod
└── prd.md

```

## 5. Functional Requirements

### 5.1 Authentication

* Read OAuth2 Desktop client credentials from `~/.config/gocal-tui/credentials.json` (or `GOCAL_CREDENTIALS_PATH`).
* Run a local HTTP loopback server on `127.0.0.1` (random available port) to capture the OAuth2 callback code.
* Store and refresh tokens automatically in `~/.config/gocal-tui/token.json` with `0600` file permissions.
* Request scope: `https://www.googleapis.com/auth/calendar`.

### 5.2 Local Cache and Synchronization

* Store calendars, events, and per-calendar `sync_token` values in `~/.local/share/gocal-tui/cache.db`.
* Initial sync: fetch events with `SingleEvents(true)` for a default window of `-30 days` to `+180 days` so Google expands recurring series and handles daylight saving shifts.
* Incremental sync: use the stored `sync_token` on subsequent runs to pull only changes. If Google returns HTTP `410 Gone`, clear the token and run a full sync.
* Run sync asynchronously in a goroutine on TUI startup and on manual refresh (`r`), updating the UI via Bubble Tea messages without blocking input.

### 5.3 Interactive TUI

* Views:
* Agenda view (default): chronological list grouped by date, highlighting the current day and next upcoming event.
* Week view: 7-column grid showing daily blocks and time ranges.
* Event detail pane: displays title, time (converted to local timezone), location, meeting link, and description.


* Keybindings:
* `j` / `k` or arrows: move selection down/up
* `h` / `l`: previous/next day or week
* `1` / `2`: switch between Agenda and Week views
* `t`: jump to today
* `a`: quick-add event (uses Google `Events.QuickAdd` natural-language endpoint)
* `n`: open full event creation modal (title, date, start, end, location, description)
* `e`: edit selected event
* `d`: delete selected event (with confirmation prompt)
* `r`: force background sync
* `/`: filter visible events by text
* `q` / `Ctrl+c`: quit


* Styling:
* Brutalist, monochrome dark palette with sharp borders (`lipgloss.NormalBorder()`), high-contrast text, and minimal accent color for the active cursor and current time indicator.



### 5.4 CLI Mode (gcalcli parity)

* `gocal-tui` (no args): launch interactive TUI.
* `gocal-tui auth`: run OAuth2 login flow.
* `gocal-tui agenda [start] [end]`: print upcoming events to stdout from local cache (trigger sync if stale).
* `gocal-tui quick "<text>"`: call Google `QuickAdd` and update local cache.
* `gocal-tui sync`: force a sync and exit.

## 6. Execution Plan for Coding Agents

### Phase 1: Project Skeleton, Auth, and Read-Only CLI

1. Initialize `go.mod` and directory structure.
2. Implement `internal/auth` with loopback OAuth2 flow and `0600` token persistence.
3. Implement `internal/gcal` to list calendars and fetch events (`SingleEvents(true)`).
4. Wire `gocal-tui auth` and `gocal-tui agenda` in Cobra.

* Verification: `go build ./...` succeeds; `gocal-tui auth` saves a valid token; `gocal-tui agenda` prints live events.

### Phase 2: SQLite Cache and Incremental Sync

1. Implement `internal/store` with `modernc.org/sqlite` tables for `calendars`, `events`, and `sync_state`.
2. Implement `internal/sync` with `syncToken` support and `410 Gone` recovery.
3. Write unit tests in `internal/store` and `internal/sync` using an in-memory SQLite database and mocked calendar responses.

* Verification: `go test ./...` passes; `gocal-tui agenda` reads from SQLite offline.

### Phase 3: Bubble Tea v2 Read-Only TUI

1. Build `internal/tui` using `charm.land/bubbletea/v2` and `lipgloss/v2`.
2. Implement Agenda view, Week view, Event detail pane, and Vim keybindings.
3. Trigger non-blocking background sync on `Init()` and refresh the model when sync completes.

* Verification: TUI opens immediately from cache, resizes cleanly, and updates when `r` is pressed.

### Phase 4: Write Operations and Polish

1. Add `quick` CLI command and `a` quick-add modal in TUI.
2. Add full create (`n`), edit (`e`), and delete (`d`) modals with optimistic local cache updates followed by API write.
3. Add `/` search filter and status bar showing last sync time and any API errors.

* Verification: Creating, editing, and deleting events in the TUI reflects in Google Calendar and survives a restart.

```

```

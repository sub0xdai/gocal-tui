# gocal-tui architecture

## Dependency direction

Dependencies point one way only. No package imports a package above it in this list.

| Package | Owns | Imports |
|---|---|---|
| `internal/config` | XDG paths, `config.json` settings, and env overrides | stdlib |
| `internal/model` | `Calendar`, `Event`, `Task`, `EventQuery`, `EventPage`, `SyncState` | stdlib |
| `internal/nlp` | Local offline natural-language event parser | `model` |
| `internal/todotxt` | Native `todo.txt` reader/writer (atomic writes) | `model` |
| `internal/store` | SQLite schema, migrations, and queries | `model` |
| `internal/auth` | OAuth2 loopback flow and token file | `config` |
| `internal/gcal` | Google Calendar v3 calls, API to `model` conversion | `model` |
| `internal/sync` | Sync policy: sync token, window, 410 recovery | `model` |
| `internal/tui` | Bubble Tea views, keymap, themes, styles | `model`, `nlp`, `sync` |
| `cmd/gocal` | Cobra wiring, exit codes, stdout formatting | all of the above |

Interfaces are declared by the consumer, not the producer.
`sync.Cache` and `sync.Source` describe what the engine needs.
`tui.Cache`, `tui.Syncer`, `tui.Writer`, and `tui.TaskSource` describe what the UI needs.
`sync` therefore imports neither `store` nor `gcal`, and the engine is testable with two fakes.

## Types cross boundaries once

`internal/model` is the only shared vocabulary.
`internal/gcal` converts Google API payloads into `model` types at the boundary, and no API type escapes that package.
`internal/store` reads and writes `model` rows, so a row never needs a second struct.
An all-day event is `model.AllDay` with midnight to midnight bounds in the calendar time zone, so ordering and overlap queries stay a single integer comparison.

## Storage

Three tables: `calendars`, `events`, `sync_state`.
`events` is keyed `(calendar_id, id)` because Google event IDs are unique per calendar, not globally.
Timestamps are unix seconds in `INTEGER` columns.
Schema version lives in `PRAGMA user_version`, and `store.migrations` is an append-only slice, so adding a change means appending one string.

## Sync

`sync.Engine.Sync` walks calendars, reads the stored `sync_token`, and appends pages of changes.
A `410 Gone` from Google surfaces as `gcal.ErrSyncTokenExpired`, which the engine treats as a signal to drop the token and run a full window sync for that calendar.
Window is `-30d` to `+180d` on `SingleEvents(true)`, so recurrence and DST are already expanded by Google.
The engine is synchronous; the TUI runs it in a `tea.Cmd` goroutine and reports back as a message.

## Errors

Each package exports typed errors it can be judged on.
Callers match with `errors.Is` and never string compare.
`ErrNotImplemented` in a package marks a boundary whose body lands in a later phase.

## Phase map

| Phase | Packages touched | Skip while unwritten |
|---|---|---|
| 1 | `auth`, `gcal`, `cmd` | `store` queries, `sync`, `tui` |
| 2 | `store`, `sync` | `tui` |
| 3 | `tui` | write paths |
| 4 | `tui`, `gcal`, `cmd` | nothing |

## Build on this machine

The root filesystem is mounted read-only, so `GOPATH` must point at a writable cache.

```sh
export GOPATH=/home/m0xu/.cache/go GOMODCACHE=/home/m0xu/.cache/go/pkg/mod
go build ./... && go test ./...
```

package store

import "fmt"

var migrations = []string{
	schemaV1,
	schemaV2,
	schemaV3,
	schemaV4,
	schemaV5,
}

const schemaV1 = `
CREATE TABLE calendars (
	id               TEXT PRIMARY KEY,
	summary          TEXT NOT NULL DEFAULT '',
	description      TEXT NOT NULL DEFAULT '',
	time_zone        TEXT NOT NULL DEFAULT '',
	background_color TEXT NOT NULL DEFAULT '',
	is_primary       INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
	is_selected      INTEGER NOT NULL DEFAULT 1 CHECK (is_selected IN (0, 1))
);

CREATE TABLE events (
	calendar_id  TEXT NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
	id           TEXT NOT NULL,
	summary      TEXT NOT NULL DEFAULT '',
	description  TEXT NOT NULL DEFAULT '',
	location     TEXT NOT NULL DEFAULT '',
	kind         TEXT NOT NULL CHECK (kind IN ('timed', 'all-day')),
	start_at     INTEGER NOT NULL,
	end_at       INTEGER NOT NULL,
	status       TEXT NOT NULL CHECK (status IN ('confirmed', 'tentative', 'cancelled')),
	html_link    TEXT NOT NULL DEFAULT '',
	meeting_link TEXT NOT NULL DEFAULT '',
	organizer    TEXT NOT NULL DEFAULT '',
	etag         TEXT NOT NULL DEFAULT '',
	recurring_id TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (calendar_id, id)
);

CREATE INDEX events_by_start ON events(start_at);
CREATE INDEX events_by_calendar_start ON events(calendar_id, start_at);

CREATE TABLE sync_state (
	calendar_id TEXT PRIMARY KEY REFERENCES calendars(id) ON DELETE CASCADE,
	sync_token  TEXT NOT NULL DEFAULT '',
	window_from INTEGER NOT NULL,
	window_to   INTEGER NOT NULL,
	synced_at   INTEGER NOT NULL
);
`

const schemaV2 = `
CREATE TABLE pending_ops (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	kind        TEXT NOT NULL CHECK (kind IN ('create', 'update', 'delete')),
	calendar_id TEXT NOT NULL,
	event_id    TEXT NOT NULL,
	payload     TEXT NOT NULL DEFAULT '',
	created_at  INTEGER NOT NULL
);

CREATE INDEX pending_ops_by_id ON pending_ops(id);
`

const schemaV3 = `
ALTER TABLE events ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;
ALTER TABLE events ADD COLUMN tags TEXT NOT NULL DEFAULT '';
`

const schemaV4 = `
CREATE TABLE events_v4 (
	calendar_id  TEXT NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
	id           TEXT NOT NULL,
	summary      TEXT NOT NULL DEFAULT '',
	description  TEXT NOT NULL DEFAULT '',
	location     TEXT NOT NULL DEFAULT '',
	kind         TEXT NOT NULL CHECK (kind IN ('timed', 'all-day', 'unscheduled')),
	start_at     INTEGER NOT NULL DEFAULT 0,
	end_at       INTEGER NOT NULL DEFAULT 0,
	status       TEXT NOT NULL CHECK (status IN ('confirmed', 'tentative', 'cancelled')),
	priority     INTEGER NOT NULL DEFAULT 0,
	tags         TEXT NOT NULL DEFAULT '',
	done         INTEGER NOT NULL DEFAULT 0 CHECK (done IN (0, 1)),
	html_link    TEXT NOT NULL DEFAULT '',
	meeting_link TEXT NOT NULL DEFAULT '',
	organizer    TEXT NOT NULL DEFAULT '',
	etag         TEXT NOT NULL DEFAULT '',
	recurring_id TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (calendar_id, id)
);

INSERT INTO events_v4 (
	calendar_id, id, summary, description, location,
	kind, start_at, end_at, status,
	priority, tags, done,
	html_link, meeting_link, organizer, etag, recurring_id
)
SELECT
	calendar_id, id, summary, description, location,
	kind, start_at, end_at, status,
	priority, tags, 0,
	html_link, meeting_link, organizer, etag, recurring_id
FROM events;

DROP TABLE events;
ALTER TABLE events_v4 RENAME TO events;

CREATE INDEX events_by_start ON events(start_at);
CREATE INDEX events_by_calendar_start ON events(calendar_id, start_at);
CREATE INDEX events_by_kind_done ON events(kind, done);

CREATE TABLE meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
`

const schemaV5 = `
ALTER TABLE events ADD COLUMN recurrence TEXT NOT NULL DEFAULT '';
`

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(migrations); i++ {
		if _, err := s.db.Exec(migrations[i]); err != nil {
			return fmt.Errorf("apply migration %d: %w", i+1, err)
		}
	}
	if version == len(migrations) {
		return nil
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	return nil
}

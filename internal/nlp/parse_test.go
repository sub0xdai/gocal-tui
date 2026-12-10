package nlp

import (
	"errors"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func TestParseValidExpressions(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, loc)

	tests := []struct {
		name      string
		input     string
		wantTitle string
		wantLoc   string
		wantKind  model.Kind
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name:      "tomorrow with 24h time defaults to 1h",
			input:     "Lunch with Alex tomorrow 12:30",
			wantTitle: "Lunch with Alex",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 11, 12, 30, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 11, 13, 30, 0, 0, loc),
		},
		{
			name:      "date only defaults to all day",
			input:     "Dentist tomorrow",
			wantTitle: "Dentist",
			wantKind:  model.AllDay,
			wantStart: time.Date(2026, 12, 11, 0, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 12, 0, 0, 0, 0, loc),
		},
		{
			name:      "next weekday with range and location",
			input:     "Design review next fri 2pm-3:30pm @HQ",
			wantTitle: "Design review",
			wantLoc:   "HQ",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 11, 14, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 11, 15, 30, 0, 0, loc),
		},
		{
			name:      "from to range with quoted location",
			input:     `Coffee with Sam on Dec 15 from 9:30am to 10:15am @"Blue Bottle"`,
			wantTitle: "Coffee with Sam",
			wantLoc:   "Blue Bottle",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 15, 9, 30, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 15, 10, 15, 0, 0, loc),
		},
		{
			name:      "duration compact with multiword location",
			input:     "Standup next mon at 9am for 45m @Room 4B",
			wantTitle: "Standup",
			wantLoc:   "Room 4B",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 14, 9, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 14, 9, 45, 0, 0, loc),
		},
		{
			name:      "duration with unit words and in offset",
			input:     "Deep work in 3 days at 14:00 for 2 hours",
			wantTitle: "Deep work",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 13, 14, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 13, 16, 0, 0, 0, loc),
		},
		{
			name:      "explicit iso date and all day",
			input:     "Offsite 2026-12-20 all day loc:Sydney",
			wantTitle: "Offsite",
			wantLoc:   "Sydney",
			wantKind:  model.AllDay,
			wantStart: time.Date(2026, 12, 20, 0, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 21, 0, 0, 0, 0, loc),
		},
		{
			name:      "day month format and noon",
			input:     "Team lunch 25 Dec 2026 at noon",
			wantTitle: "Team lunch",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 25, 12, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 25, 13, 0, 0, 0, loc),
		},
		{
			name:      "plus weeks offset and inferred meridiem range",
			input:     "Sprint planning +2w 2-3pm",
			wantTitle: "Sprint planning",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 24, 14, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 24, 15, 0, 0, 0, loc),
		},
		{
			name:      "slash date rolls to next year if past",
			input:     "Tax prep 01/15 at 10am",
			wantTitle: "Tax prep",
			wantKind:  model.Timed,
			wantStart: time.Date(2027, 1, 15, 10, 0, 0, 0, loc),
			wantEnd:   time.Date(2027, 1, 15, 11, 0, 0, 0, loc),
		},
		{
			name:      "this weekday on same day resolves today",
			input:     "Sync this thu 5pm",
			wantTitle: "Sync",
			wantKind:  model.Timed,
			wantStart: time.Date(2026, 12, 10, 17, 0, 0, 0, loc),
			wantEnd:   time.Date(2026, 12, 10, 18, 0, 0, 0, loc),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Parse(tc.input, now, loc)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.input, err)
			}
			ev := res.Event
			if ev.Summary != tc.wantTitle {
				t.Fatalf("Summary = %q, want %q", ev.Summary, tc.wantTitle)
			}
			if ev.Location != tc.wantLoc {
				t.Fatalf("Location = %q, want %q", ev.Location, tc.wantLoc)
			}
			if ev.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q", ev.Kind, tc.wantKind)
			}
			if !ev.Start.Equal(tc.wantStart) || !ev.End.Equal(tc.wantEnd) {
				t.Fatalf(
					"got [%v, %v), want [%v, %v)",
					ev.Start, ev.End, tc.wantStart, tc.wantEnd,
				)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)

	if _, err := Parse("   ", now, time.UTC); !errors.Is(err, ErrEmptyInput) {
		t.Fatalf("expected ErrEmptyInput, got %v", err)
	}
	if _, err := Parse("tomorrow 3pm", now, time.UTC); !errors.Is(err, ErrEmptyTitle) {
		t.Fatalf("expected ErrEmptyTitle, got %v", err)
	}
	_, err := Parse("Meeting tomorrow 4pm-2pm", now, time.UTC)
	if !errors.Is(err, ErrInvalidTimeRange) {
		t.Fatalf("expected ErrInvalidTimeRange, got %v", err)
	}
}

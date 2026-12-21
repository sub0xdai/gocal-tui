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

func TestParseNotesAndFormatRoundTrip(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, loc)

	res, err := Parse(
		`Design sync tomorrow 14:00-15:00 @"Room 4B" // meet at 5pm https://example.com`,
		now,
		loc,
	)
	if err != nil {
		t.Fatalf("Parse with notes: %v", err)
	}
	ev := res.Event
	if ev.Summary != "Design sync" || ev.Location != "Room 4B" {
		t.Fatalf("unexpected summary/loc: %+v", ev)
	}
	if ev.Description != "meet at 5pm https://example.com" {
		t.Fatalf("Description = %q", ev.Description)
	}

	formatted := Format(ev, loc)
	want := `Design sync 2026-12-11 14:00-15:00 @"Room 4B" // meet at 5pm https://example.com`
	if formatted != want {
		t.Fatalf("Format = %q, want %q", formatted, want)
	}

	round, err := Parse(formatted, now, loc)
	if err != nil {
		t.Fatalf("round-trip Parse: %v", err)
	}
	if round.Event.Summary != ev.Summary ||
		round.Event.Location != ev.Location ||
		round.Event.Description != ev.Description ||
		round.Event.Kind != ev.Kind ||
		!round.Event.Start.Equal(ev.Start) ||
		!round.Event.End.Equal(ev.End) {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", round.Event, ev)
	}

	allDayEv := model.Event{
		Summary:  "Company Offsite",
		Kind:     model.AllDay,
		Start:    time.Date(2026, 12, 20, 0, 0, 0, 0, loc),
		End:      time.Date(2026, 12, 21, 0, 0, 0, 0, loc),
		Location: "HQ",
	}
	allDayStr := Format(allDayEv, loc)
	if allDayStr != "Company Offsite 2026-12-20 all-day @HQ" {
		t.Fatalf("allDay Format = %q", allDayStr)
	}
	roundAllDay, err := Parse(allDayStr, now, loc)
	if err != nil {
		t.Fatalf("allDay round-trip: %v", err)
	}
	if roundAllDay.Event.Kind != model.AllDay ||
		roundAllDay.Event.Summary != allDayEv.Summary ||
		roundAllDay.Event.Location != "HQ" ||
		!roundAllDay.Event.Start.Equal(allDayEv.Start) {
		t.Fatalf("allDay round-trip mismatch: %+v", roundAllDay.Event)
	}
}

func TestParsePrioritiesAndTags(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, loc)

	res, err := Parse(
		"Ship release tomorrow 10am @HQ p1 #Work #launch #work // checklist ready",
		now,
		loc,
	)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	ev := res.Event
	if ev.Summary != "Ship release" || ev.Location != "HQ" {
		t.Fatalf("unexpected summary/location: %+v", ev)
	}
	if ev.Priority != model.PriorityHigh {
		t.Fatalf("Priority = %v, want PriorityHigh", ev.Priority)
	}
	if len(ev.Tags) != 2 || ev.Tags[0] != "work" || ev.Tags[1] != "launch" {
		t.Fatalf("Tags = %v, want [work launch]", ev.Tags)
	}
	if ev.Description != "checklist ready" {
		t.Fatalf("Description = %q", ev.Description)
	}

	formatted := Format(ev, loc)
	want := "Ship release 2026-12-11 10:00-11:00 @HQ (A) #work #launch // checklist ready"
	if formatted != want {
		t.Fatalf("Format = %q, want %q", formatted, want)
	}

	res2, err := Parse("Call bank today !2 #finance", now, loc)
	if err != nil || res2.Event.Priority != model.PriorityMed {
		t.Fatalf("expected PriorityMed for !2, got %+v err=%v", res2.Event, err)
	}
	res3, err := Parse("Read book p3 #reading", now, loc)
	if err != nil || res3.Event.Priority != model.PriorityLow {
		t.Fatalf("expected PriorityLow for p3, got %+v err=%v", res3.Event, err)
	}
	res4, err := Parse("(B) Buy macbook @shops +tech due:2026-12-20", now, loc)
	if err != nil || res4.Event.Priority != model.PriorityMed ||
		res4.Event.Summary != "Buy macbook" || res4.Event.Location != "shops" ||
		len(res4.Event.Tags) != 1 || res4.Event.Tags[0] != "tech" ||
		res4.Event.Start.Format("2006-01-02") != "2026-12-20" {
		t.Fatalf("tuxedo syntax parse failed: %+v err=%v", res4.Event, err)
	}
	res5, err := Parse("(C) Buy a book +study due:tomorrow", now, loc)
	if err != nil || res5.Event.Priority != model.PriorityLow ||
		res5.Event.Summary != "Buy a book" ||
		res5.Event.Start.Format("2006-01-02") != "2026-12-11" {
		t.Fatalf("tuxedo (C) + due:tomorrow parse failed: %+v err=%v", res5.Event, err)
	}
}

func TestParseWithDefaultDate(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, loc)
	focused := time.Date(2026, 12, 18, 0, 0, 0, 0, loc)

	res, err := ParseWithDefaultDate("Dentist 2pm", now, focused, loc)
	if err != nil {
		t.Fatalf("ParseWithDefaultDate: %v", err)
	}
	wantStart := time.Date(2026, 12, 18, 14, 0, 0, 0, loc)
	if !res.Event.Start.Equal(wantStart) {
		t.Fatalf("Start = %v, want %v", res.Event.Start, wantStart)
	}

	rel, err := ParseWithDefaultDate("Lunch tomorrow 12:30", now, focused, loc)
	if err != nil {
		t.Fatalf("ParseWithDefaultDate explicit: %v", err)
	}
	wantRel := time.Date(2026, 12, 11, 12, 30, 0, 0, loc)
	if !rel.Event.Start.Equal(wantRel) {
		t.Fatalf("explicit tomorrow Start = %v, want %v", rel.Event.Start, wantRel)
	}
}

func TestParseAndFormatRecurrence(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, loc)

	cases := []struct {
		input    string
		wantRule string
		wantFmt  string
		wantSum  string
	}{
		{
			input:    "Standup every monday 9am @Zoom",
			wantRule: "RRULE:FREQ=WEEKLY;BYDAY=MO",
			wantFmt:  "every mon",
			wantSum:  "Standup",
		},
		{
			input:    "Gym every mon,wed,fri 7am",
			wantRule: "RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR",
			wantFmt:  "every mon,wed,fri",
			wantSum:  "Gym",
		},
		{
			input:    "Pay rent monthly until 2027-06-01",
			wantRule: "RRULE:FREQ=MONTHLY;UNTIL=20270601T235959Z",
			wantFmt:  "monthly until 2027-06-01",
			wantSum:  "Pay rent",
		},
		{
			input:    "Sprint retro every 2 weeks 3pm",
			wantRule: "RRULE:FREQ=WEEKLY;INTERVAL=2",
			wantFmt:  "every 2 weeks",
			wantSum:  "Sprint retro",
		},
		{
			input:    "Journal daily 8am",
			wantRule: "RRULE:FREQ=DAILY",
			wantFmt:  "daily",
			wantSum:  "Journal",
		},
	}

	for _, tc := range cases {
		res, err := ParseItem(tc.input, now, now, loc)
		if err != nil {
			t.Fatalf("ParseItem(%q): %v", tc.input, err)
		}
		if res.Event.Kind == model.Unscheduled {
			t.Fatalf("ParseItem(%q) should be scheduled, got Unscheduled", tc.input)
		}
		if res.Event.Summary != tc.wantSum {
			t.Fatalf("ParseItem(%q) summary = %q, want %q", tc.input, res.Event.Summary, tc.wantSum)
		}
		if len(res.Event.Recurrence) != 1 || res.Event.Recurrence[0] != tc.wantRule {
			t.Fatalf("ParseItem(%q) recurrence = %v, want [%s]", tc.input, res.Event.Recurrence, tc.wantRule)
		}
		if gotFmt := FormatRecurrence(res.Event.Recurrence); gotFmt != tc.wantFmt {
			t.Fatalf("FormatRecurrence(%v) = %q, want %q", res.Event.Recurrence, gotFmt, tc.wantFmt)
		}
	}
}

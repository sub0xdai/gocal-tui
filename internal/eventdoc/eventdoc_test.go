package eventdoc

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func TestEncodeDecodeTimedRoundTrip(t *testing.T) {
	loc := time.FixedZone("AEST", 10*3600)
	prev := model.Event{
		CalendarID:  "primary",
		ID:          "ev-1",
		Summary:     "Design review",
		Description: "Line one\n\n- bullet",
		Location:    "Room 4B",
		Kind:        model.Timed,
		Start:       time.Date(2026, 12, 13, 14, 0, 0, 0, loc),
		End:         time.Date(2026, 12, 13, 15, 30, 0, 0, loc),
		Status:      model.Confirmed,
		Priority:    model.PriorityHigh,
		Tags:        []string{"work", "q4"},
		MeetingLink: "https://meet.example/abc",
		ETag:        "etag-1",
	}
	encoded := Encode(prev, loc)
	got, err := Decode(prev, encoded, loc)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !EqualEditable(prev, got) {
		t.Fatalf("round-trip mismatch:\nprev=%+v\ngot=%+v", prev, got)
	}
	if got.ID != prev.ID || got.MeetingLink != prev.MeetingLink || got.ETag != prev.ETag {
		t.Fatalf("immutable fields lost: %+v", got)
	}
}

func TestEncodeDecodeAllDayMultiDay(t *testing.T) {
	loc := time.UTC
	prev := model.Event{
		CalendarID: "primary",
		ID:         "ev-2",
		Summary:    "Offsite",
		Kind:       model.AllDay,
		Start:      time.Date(2026, 12, 14, 0, 0, 0, 0, loc),
		End:        time.Date(2026, 12, 17, 0, 0, 0, 0, loc),
	}
	encoded := Encode(prev, loc)
	if !strings.Contains(encoded, "all_day: true") ||
		!strings.Contains(encoded, "end_date: 2026-12-16") {
		t.Fatalf("unexpected all-day encoding:\n%s", encoded)
	}
	got, err := Decode(prev, encoded, loc)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !EqualEditable(prev, got) {
		t.Fatalf("all-day mismatch: prev=%+v got=%+v", prev, got)
	}
}

func TestDecodeDetectsMutationsAndRejectsInvalid(t *testing.T) {
	loc := time.UTC
	prev := model.Event{
		ID:      "ev-3",
		Summary: "Standup",
		Kind:    model.Timed,
		Start:   time.Date(2026, 12, 13, 9, 0, 0, 0, loc),
		End:     time.Date(2026, 12, 13, 9, 30, 0, 0, loc),
	}
	edited := strings.Join([]string{
		"---",
		"summary: Team Standup",
		"date: 2026-12-13",
		"start: 09:15",
		"end: 09:45",
		"all_day: false",
		"location: Zoom",
		"priority: P2",
		"tags: #Eng, sync, eng",
		"---",
		"",
		"Bring metrics.",
	}, "\n")
	got, err := Decode(prev, edited, loc)
	if err != nil {
		t.Fatalf("Decode edited: %v", err)
	}
	if EqualEditable(prev, got) {
		t.Fatal("expected EqualEditable to be false after edit")
	}
	if got.Summary != "Team Standup" || got.Location != "Zoom" || got.Priority != model.PriorityMed {
		t.Fatalf("unexpected decoded fields: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "eng" || got.Tags[1] != "sync" {
		t.Fatalf("unexpected tags: %+v", got.Tags)
	}
	if got.Description != "Bring metrics." {
		t.Fatalf("unexpected description: %q", got.Description)
	}

	badCases := []string{
		"no frontmatter",
		"---\nsummary: \ndate: 2026-12-13\nstart: 09:00\nend: 10:00\n---",
		"---\nsummary: x\ndate: 2026-12-13\nstart: 10:00\nend: 09:00\n---",
		"---\nsummary: x\ndate: 2026-12-13\nstart: 09:00\nend: 10:00\npriority: P9\n---",
	}
	for _, tc := range badCases {
		if _, err := Decode(prev, tc, loc); !errors.Is(err, ErrInvalidDoc) {
			t.Errorf("expected ErrInvalidDoc for %q, got %v", tc, err)
		}
	}
}

func TestEncodeDecodeUnscheduledAndPromote(t *testing.T) {
	loc := time.UTC
	item := model.Event{
		CalendarID: "primary",
		ID:         "local-1",
		Summary:    "Build a honeypot",
		Kind:       model.Unscheduled,
		Priority:   model.PriorityHigh,
		Tags:       []string{"sec"},
		Done:       false,
	}
	encoded := Encode(item, loc)
	got, err := Decode(item, encoded, loc)
	if err != nil {
		t.Fatalf("Decode unscheduled: %v", err)
	}
	if !EqualEditable(item, got) || got.Kind != model.Unscheduled {
		t.Fatalf("unscheduled mismatch: got=%+v", got)
	}
	promotedRaw := strings.Replace(
		encoded,
		"date:\nstart:\nend:",
		"date: 2026-12-15\nstart: 14:00\nend: 15:00",
		1,
	)
	promoted, err := Decode(item, promotedRaw, loc)
	if err != nil {
		t.Fatalf("Decode promoted: %v", err)
	}
	if promoted.Kind != model.Timed || promoted.Start.Day() != 15 || promoted.Start.Hour() != 14 {
		t.Fatalf("expected promoted timed event, got %+v", promoted)
	}
}

package replay

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/material"
)

func TestReplayOrderTimingAndContinuedPages(t *testing.T) {
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	rows := []material.Record{
		{ID: "first", Role: "user", Time: start, Text: "FIRST\n" + strings.Repeat("body\n", 40) + "LAST"},
		{ID: "second", Role: "assistant", Time: start.Add(time.Hour), Text: "second"},
		{ID: "third", Role: "tool", Time: start.Add(-time.Hour), Text: "third"},
		{ID: "fourth", Text: "fourth"},
	}
	screens, err := Timeline(rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(screens) != 5 || screens[0].At != 0 || screens[1].At != 0.2 || screens[2].At != 2.2 || screens[3].At < 2.39 || screens[4].At < 2.59 {
		t.Fatalf("unexpected pagination/timing: %+v", screens)
	}
	if !strings.Contains(screens[0].Text, "FIRST") || !strings.Contains(screens[1].Text, "LAST") || !strings.Contains(screens[2].Text, "second") {
		t.Fatal("record order or beginning of long record was lost")
	}
	for _, screen := range screens {
		if len(strings.Split(screen.Text, "\n")) > 30 {
			t.Fatal("screen exceeds viewport")
		}
	}
	if rows[0].Text != "FIRST\n"+strings.Repeat("body\n", 40)+"LAST" {
		t.Fatal("source changed")
	}
}

func TestReplayCastIsDataNotTerminalControl(t *testing.T) {
	rows := []material.Record{{ID: "synthetic:0", Role: "user", Text: "printf 'never execute'\n\x1b[31mvisible\x1b[0m\x1b]52;c;clipboard\x07\x00\x1b]unterminated"}}
	screens, err := Timeline(rows)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(screens[0].Text, "\x1b") || strings.Contains(screens[0].Text, "clipboard") || !strings.Contains(screens[0].Text, "visible") {
		t.Fatalf("control sequence survived: %q", screens[0].Text)
	}
	var output bytes.Buffer
	if err := Cast(&output, screens, Report{RecordIDs: []string{"synthetic:0"}, Timing: Timing}); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	var header struct {
		Version, Width, Height int
		Midden                 Report
	}
	if err := decoder.Decode(&header); err != nil || header.Version != 2 || header.Width != 110 || header.Height != 30 || header.Midden.RecordIDs[0] != "synthetic:0" {
		t.Fatalf("header: %+v, %v", header, err)
	}
	var event []any
	if err := decoder.Decode(&event); err != nil || event[0] != float64(0) || event[1] != "o" || !strings.Contains(event[2].(string), "never execute") {
		t.Fatalf("output event: %v, %v", event, err)
	}
	if err := decoder.Decode(&event); err != nil || event[0] != float64(1) {
		t.Fatalf("final hold: %v, %v", event, err)
	}
}

func TestReplayBoundsAndUTF8(t *testing.T) {
	for _, rows := range [][]material.Record{nil, make([]material.Record, 201), {{Text: strings.Repeat("x", (1<<20)+1)}}, {{Text: strings.Repeat("\n", 26*MaxScreens+1)}}} {
		if _, err := Timeline(rows); err == nil {
			t.Fatal("unbounded selection accepted")
		}
	}
	screens, err := Timeline([]material.Record{{Text: strings.Repeat("é", 111)}})
	if err != nil || !strings.Contains(screens[0].Text, strings.Repeat("é", 110)+"\né") {
		t.Fatalf("UTF-8 wrap: %+v, %v", screens, err)
	}
}

package index

import (
	"testing"
	"time"

	"github.com/kayiik/midden/internal/core"
)

func TestSessionKeyPreventsSameIDDifferentPathCollision(t *testing.T) {
	db, err := OpenAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)
	first := core.Session{
		Tool:           core.ToolClaude,
		ID:             "shared-id",
		Dir:            "/work/alpha",
		Title:          "Alpha store session",
		TranscriptPath: "/stores/a/shared-id.jsonl",
		Created:        now.Add(-time.Hour),
		Updated:        now.Add(-time.Minute),
	}
	second := core.Session{
		Tool:           core.ToolClaude,
		ID:             "shared-id",
		Dir:            "/work/beta",
		Title:          "Beta store session",
		TranscriptPath: "/stores/b/shared-id.jsonl",
		Created:        now.Add(-time.Hour),
		Updated:        now,
	}

	// Same batch collision: both sessions with identical (tool, id) from two
	// different source paths must survive with distinct salted SessionKeys.
	if err := db.PutSessions([]core.Session{first, second}); err != nil {
		t.Fatal(err)
	}
	got, err := db.Sessions(core.Scope{IncludeNoise: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 distinct sessions across two source paths, got %d: %+v", len(got), got)
	}
	if got[0].Key == "" || got[1].Key == "" || got[0].Key == got[1].Key {
		t.Fatalf("expected distinct non-empty path-salted SessionKeys, got %q and %q", got[0].Key, got[1].Key)
	}

	// Sequential scan collision: a third source path reusing the same raw ID
	// in a later scan must not overwrite the existing row.
	db2, err := OpenAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if err := db2.PutSessions([]core.Session{first}); err != nil {
		t.Fatal(err)
	}
	if err := db2.PutSessions([]core.Session{second}); err != nil {
		t.Fatal(err)
	}
	seqGot, err := db2.Sessions(core.Scope{IncludeNoise: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(seqGot) != 2 {
		t.Fatalf("sequential scan overwrote different source path: got %d rows: %+v", len(seqGot), seqGot)
	}
	if seqGot[0].Key == seqGot[1].Key {
		t.Fatalf("expected distinct keys across sequential scans: %+v", seqGot)
	}
}

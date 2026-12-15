package index

import (
	"testing"
	"time"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
)

func TestScanAdoptsLegacySessionsBySourcePath(t *testing.T) {
	for _, mode := range []string{"full", "partial"} {
		t.Run(mode, func(t *testing.T) {
			db, err := OpenAt(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			now := time.Now().Truncate(time.Second)
			sources := []core.Session{
				{Tool: core.ToolClaude, ID: "file", Dir: "project", TranscriptPath: "file.jsonl"},
				{Tool: core.ToolOpencode, ID: "database", Dir: "project"},
				{Tool: core.ToolClaude, ID: "moved", Dir: "project", TranscriptPath: "old.jsonl"},
			}
			for _, s := range sources {
				// Migrating a pre-SessionKey index leaves an empty key on every existing row.
				if _, err := db.SQL().Exec(`INSERT INTO sessions(tool,id,dir,transcript,seen_at) VALUES(?,?,?,?,?)`,
					s.Tool, s.ID, s.Dir, s.TranscriptPath, now.Unix()); err != nil {
					t.Fatal(err)
				}
				if err := db.PutManifest(&assay.Manifest{Tool: string(s.Tool), SessionID: s.ID}, 10, now); err != nil {
					t.Fatal(err)
				}
				if err := db.ReplaceSessionRecords(s, []FTSRecord{{Body: "legacy " + s.ID}}); err != nil {
					t.Fatal(err)
				}
			}
			sources[2].TranscriptPath = "new.jsonl"
			var tools []core.Tool
			if mode == "full" {
				tools = []core.Tool{core.ToolClaude, core.ToolOpencode}
			}
			ids, err := db.PutScanSessions(core.ResolveSessionKeys(sources), tools, 1, now)
			if err != nil || len(ids) != len(sources) {
				t.Fatalf("scan IDs %v: %v", ids, err)
			}
			for i, s := range sources {
				wantID := s.ID
				wantHits := 1
				if s.ID == "moved" && mode == "partial" {
					wantID = s.SessionKey().QualifiedID()
				} else if s.ID == "moved" {
					wantHits = 0
				}
				if ids[i] != wantID {
					t.Errorf("source %s: stored ID %s, want %s", s.ID, ids[i], wantID)
				}
				if db.ManifestFresh(string(s.Tool), s.ID, 10, now) != (wantHits == 1) {
					t.Errorf("source %s: unexpected manifest freshness", s.ID)
				}
				hits, err := db.SearchFTS("legacy "+s.ID, core.Scope{}, 2)
				if err != nil || len(hits) != wantHits || (len(hits) == 1 && hits[0].SessionID != s.ID) {
					t.Errorf("source %s: expected %d legacy hits, got %v, %v", s.ID, wantHits, hits, err)
				}
			}
		})
	}
}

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

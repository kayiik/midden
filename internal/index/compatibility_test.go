package index

import (
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestRecordedVersionSurvivesIndexAndPeekCache(t *testing.T) {
	t.Setenv("MIDDEN_HOME", t.TempDir())
	db, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := core.Session{Tool: core.ToolCodex, ID: "version-fixture", Dir: "/synthetic/work", Version: "0.163.0", TranscriptPath: filepath.Join(t.TempDir(), "rollout.jsonl")}
	if err := db.PutSessions([]core.Session{s}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Sessions(core.Scope{IncludeNoise: true})
	if err != nil || len(rows) != 1 || rows[0].Version != s.Version {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	if status, _ := rows[0].Compatibility(); status != "untested" {
		t.Fatal("index read lost the warning")
	}
	cache, err := db.PeekCache()
	if err != nil || cache[s.TranscriptPath].Version != s.Version {
		t.Fatalf("cache %+v, %v", cache, err)
	}
	snap, err := db.ReadSessionSnapshot()
	if err != nil || len(snap.Sessions) != 1 || snap.Sessions[0].Version != s.Version {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
}

package find

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/core"
)

func TestRankingConsidersOlderCandidatesBeforeLimitingHits(t *testing.T) {
	dir := t.TempDir()
	recent := transcript(t, dir, "recent", `{"text":"release"}`)
	older := transcript(t, dir, "older", `{"text":"release"}`, `{"text":"release fixed"}`, `{"text":"release checked"}`)
	older.Updated = recent.Updated.Add(-time.Hour)
	result := Sessions([]core.Session{recent, older}, "release", Options{MaxHits: 1})
	if len(result.Hits) != 1 || result.Hits[0].Session.ID != "older" || result.Scanned != 2 || result.Omitted != 1 {
		t.Fatalf("ranked result: %+v", result)
	}
}

func TestOpenCodeTextSearchReadsOrderedRowsWithoutChangingTheDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE part(id TEXT,session_id TEXT,time_created INTEGER,data TEXT);
	INSERT INTO part VALUES('p0','ses_fixture',1,'{"type":"tool","state":{"output":"only-in-tool"}}');
	INSERT INTO part VALUES('p1','ses_fixture',2,'{"type":"text","text":"Release pipeline failed."}');
	INSERT INTO part VALUES('p2','ses_fixture',3,'{"type":"text","text":"The release pipeline was fixed."}');
	INSERT INTO part VALUES('p3','ses_other',4,'{"type":"text","text":"release pipeline elsewhere"}');`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(path)
	t.Setenv("MIDDEN_OPENCODE_DB", path)
	input := []core.Session{{Tool: core.ToolOpencode, ID: "ses_fixture"}}
	result := Sessions(input, "release pipeline", Options{})
	if len(result.Hits) != 1 || result.Hits[0].Matches != 2 || result.Hits[0].RecordIndex == nil || *result.Hits[0].RecordIndex != 1 {
		t.Fatalf("result: %+v", result)
	}
	if other := Sessions(input, "only-in-tool", Options{}); len(other.Hits) != 0 {
		t.Fatal("tool state was searched as visible text")
	}
	if limited := Sessions(input, "release pipeline", Options{MaxBytesPerSession: 1}); !limited.Truncated || len(limited.Hits) != 0 {
		t.Fatalf("byte cap: %+v", limited)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("text search modified the source database")
	}
}

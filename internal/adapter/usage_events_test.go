package adapter

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestCodexUsageEventsAreDeltasAndDoNotRepeatCumulativeReports(t *testing.T) {
	root := t.TempDir()
	path := writeCodexRollout(t, root, codexMainID, codexMainRollout(t, codexWorkspace)...)
	events, err := (&Codex{Root: root}).UsageEvents(core.Session{ID: codexMainID, TranscriptPath: path})
	if err != nil || len(events) != 2 {
		t.Fatalf("%+v, %v", events, err)
	}
	if events[0].InputTokens != 400 || events[1].InputTokens != 600 || events[1].CacheRead != 1400 || events[1].OutputTokens != 100 {
		t.Fatalf("delta events: %+v", events)
	}
	if events[0].At.IsZero() || events[0].USD != nil {
		t.Fatal("timestamp or missing-cost attribution is wrong")
	}
}

func TestOpenCodeUsageEventsDistinguishMissingAndZeroCost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE message(id TEXT,session_id TEXT,time_created INTEGER,data TEXT);
	INSERT INTO message VALUES('a','fixture',1760000000000,'{"role":"assistant","modelID":"model-a","cost":0,"tokens":{"input":100,"output":10}}');
	INSERT INTO message VALUES('b','fixture',1760000001000,'{"role":"assistant","modelID":"model-a","tokens":{"input":200,"output":20}}');
	INSERT INTO message VALUES('c','fixture',1760000002000,'{"role":"user","tokens":{"input":900}}');`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(path)
	events, err := (&Opencode{DB: path}).UsageEvents(core.Session{ID: "fixture"})
	if err != nil || len(events) != 2 || events[0].USD == nil || *events[0].USD != 0 || events[1].USD != nil {
		t.Fatalf("%+v, %v", events, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("usage inspection modified the source")
	}
}

func TestClaudeUsageEventsKeepMessageIdentityAndTimestamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.jsonl")
	text := `{"type":"assistant","timestamp":"2026-10-07T12:00:00Z","message":{"id":"call-a","model":"model-a","usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":30}}}` + "\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	events, err := (&Claude{}).UsageEvents(core.Session{TranscriptPath: path})
	if err != nil || len(events) != 1 || events[0].ID != "call-a" || events[0].InputTokens != 10 || events[0].CacheRead != 30 || events[0].At.IsZero() {
		t.Fatalf("%+v, %v", events, err)
	}
}

func TestCopilotUsageEventsKeepCreditsSeparateFromDollarCost(t *testing.T) {
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "session-store.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE assistant_usage_events(session_id TEXT,created_at TEXT,model TEXT,input_tokens INTEGER,output_tokens INTEGER,
	cache_read_tokens INTEGER,cache_write_tokens INTEGER,reasoning_tokens INTEGER,total_nano_aiu INTEGER,duration_ms INTEGER);
	INSERT INTO assistant_usage_events VALUES('fixture','2026-10-07T12:00:00Z','model-a',100,10,50,5,2,250000000,1200);`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	events, err := (&Copilot{Root: root}).UsageEvents(core.Session{ID: "fixture"})
	if err != nil || len(events) != 1 || events[0].AIU == nil || *events[0].AIU != 0.25 || events[0].USD != nil || events[0].At.IsZero() {
		t.Fatalf("%+v, %v", events, err)
	}
}

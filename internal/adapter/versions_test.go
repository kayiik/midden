package adapter

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestOpencodeRecordedVersionComesFromTheSessionRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE session (id TEXT, directory TEXT, title TEXT, time_created INTEGER,
		time_updated INTEGER, time_archived INTEGER, parent_id TEXT, version TEXT);
		CREATE TABLE message (session_id TEXT);
		INSERT INTO session VALUES ('ses_version', '/synthetic/work', 'Version regression', 1760000000000, 1760000000000, 0, NULL, '1.20.0');`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(path)
	rows, err := (&Opencode{DB: path}).Sessions(core.Scope{IncludeNoise: true})
	if err != nil || len(rows) != 1 || rows[0].Version != "1.20.0" {
		t.Fatalf("%+v, %v", rows, err)
	}
	if status, _ := rows[0].Compatibility(); status != "untested" {
		t.Fatal("untested OpenCode writer was not identified")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("reading the version modified the source database")
	}
}

func TestTranscriptWriterVersionIsNotTheSchemaVersion(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`{"type":"session.start","data":{"version":1,"copilotVersion":"1.0.92-3"}}`, "1.0.92-3"},
		{`{"type":"user","version":"2.1.273","message":{"content":"Synthetic task"}}`, "2.1.273"},
		{`{"type":"session.start","data":{"version":1}}`, ""},
	} {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		if err := os.WriteFile(path, []byte(tc.data+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := transcriptVersion(path); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
		after, _ := os.ReadFile(path)
		if string(after) != tc.data+"\n" {
			t.Fatal("version inspection changed the source")
		}
	}
}

func TestClaudeRecordedVersionSurvivesPeekCache(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects", "fixture", "session.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"type":"user","cwd":"/synthetic/work","version":"2.1.273","timestamp":"2026-10-01T00:00:00Z","message":{"content":"Build the synthetic report."}}` + "\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	SetPeekCache(map[string]PeekEntry{path: {Cwd: "/synthetic/work", Title: "Cached title", Size: fi.Size(), ModUnix: fi.ModTime().Unix(), Version: "2.1.273"}})
	t.Cleanup(func() { SetPeekCache(nil) })
	sessions, err := (&Claude{Root: root}).Sessions(core.Scope{IncludeNoise: true})
	if err != nil || len(sessions) != 1 || sessions[0].Version != "2.1.273" {
		t.Fatalf("%+v, %v", sessions, err)
	}
	if status, _ := sessions[0].Compatibility(); status != "untested" {
		t.Fatal("a cached version lost its compatibility warning")
	}
}

package index

import (
	"strings"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/core"
)

func TestTrigramIndexIndexesReplacesAndRedacts(t *testing.T) {
	db, err := OpenAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	session := core.Session{
		Tool: core.ToolCopilot, ID: "fixture",
		Dir: "/synthetic", Title: "Synthetic",
		Updated: time.Unix(1700000000, 0),
	}
	if err = db.PutSessions([]core.Session{session}); err != nil {
		t.Fatal(err)
	}
	if err = db.ReplaceSessionRecords(session, []FTSRecord{{
		Tool: core.ToolCopilot, SessionID: "fixture",
		RecordIndex: 3, RecordID: "3",
		Body: `The synthetic Needle is ghp_` + strings.Repeat("a", 36),
	}, {
		RecordIndex: 10, Body: "Needle in a later record",
	}}); err != nil {
		t.Fatal(err)
	}

	hits, err := db.SearchFTS("Needle", core.Scope{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].SessionID != "fixture" || hits[0].RecordIndex != 3 {
		t.Fatalf("trigram hit missing: %+v", hits)
	}
	if strings.Contains(hits[0].Body, "ghp_") {
		t.Fatal("search index retained a credential")
	}

	if err = db.ReplaceSessionRecords(session, []FTSRecord{{
		Tool: core.ToolCopilot, SessionID: "fixture",
		RecordIndex: 4, RecordID: "4", Body: "A replacement row",
	}}); err != nil {
		t.Fatal(err)
	}
	hits, err = db.SearchFTS("Needle", core.Scope{}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("replacement did not remove old rows: %+v", hits)
	}
}

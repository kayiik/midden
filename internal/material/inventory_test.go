package material

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
)

func TestInventoryUsesBoundedExactSourceScope(t *testing.T) {
	service, source, _ := fixture(t)
	result, err := List(service.Roots, core.Scope{Tools: []core.Tool{source.Tool}, IDs: []string{source.ID}, IncludeNoise: true}, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Sessions) != 1 || result.Matched != 1 || result.Total != 1 || result.NextOffset != nil {
		t.Fatalf("inventory scope wrong: %+v", result)
	}
	if result.Sessions[0].ID != source.ID {
		t.Fatal("wrong source identity")
	}
	if _, err = List(service.Roots, core.Scope{Tools: []core.Tool{"unsupported"}}, 0, 1); err == nil {
		t.Fatal("invalid tool widened inventory")
	}
}

func TestInventoryReportsReadablePartialStoreEvenWhenNothingMatches(t *testing.T) {
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "session-store.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE sessions (id, cwd, summary, repository, created_at, updated_at);
			CREATE TABLE turns (session_id, turn_index, user_message);
			INSERT INTO sessions VALUES ('usable','/one','Earlier work','','',''), ('missing',NULL,'','','','');`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	roots := adapter.Roots{Copilot: root, Strict: true}
	for workspace, want := range map[string]int{"one": 1, "elsewhere": 0} {
		got, err := List(roots, core.Scope{Workspace: workspace, IncludeNoise: true}, 0, 20)
		if err != nil || len(got.Sessions) != want || !got.Partial || len(got.Warnings) == 0 ||
			len(got.StoresRead) != 1 || got.StoresRead[0] != core.ToolCopilot {
			t.Errorf("partial store incorrectly reported for %q: %+v, %v", workspace, got, err)
		}
	}
	if _, err := List(adapter.Roots{Strict: true}, core.Scope{Tools: []core.Tool{core.ToolCopilot}}, 0, 20); err == nil {
		t.Fatal("unavailable store reported as a successful empty read")
	}
}

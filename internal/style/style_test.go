package style

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
)

func TestStyleSelectionPreservesUserEditsAndDoesNotWriteOnRead(t *testing.T) {
	cwd, state := t.TempDir(), t.TempDir()
	selected, err := Load(cwd, state, "")
	if err != nil || selected.Origin != "default" {
		t.Fatalf("%+v, %v", selected, err)
	}
	files, _ := os.ReadDir(cwd)
	if len(files) != 0 {
		t.Fatal("reading a default style wrote a file")
	}
	user := filepath.Join(state, "style.md")
	os.WriteFile(user, []byte("User voice"), 0600)
	selected, err = Load(cwd, state, "")
	if err != nil || selected.Text != "User voice" || selected.Origin != "user" {
		t.Fatalf("%+v, %v", selected, err)
	}
	project := filepath.Join(cwd, Filename)
	if err := Init(project, adapter.Roots{Strict: true}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(project, []byte("Team voice"), 0600)
	selected, err = Load(cwd, state, "")
	if err != nil || selected.Text != "Team voice" || selected.Origin != "project" {
		t.Fatalf("%+v, %v", selected, err)
	}
	if err := Init(project, adapter.Roots{Strict: true}); err == nil {
		t.Fatal("init overwrote edited guidance")
	}
	selected, _ = Load(cwd, state, user)
	if selected.Text != "User voice" || selected.Origin != "explicit" {
		t.Fatalf("explicit: %+v", selected)
	}
}

func TestStyleCannotCreateDirectoriesInsideASourceStore(t *testing.T) {
	root := t.TempDir()
	if err := Init(filepath.Join(root, "new", "style.md"), adapter.Roots{Codex: root, Strict: true}); err == nil {
		t.Fatal("style init wrote into a Codex store")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatal("a refused style init created source directories")
	}
}

func TestStyleReadFiltersRecognisableCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "style.md")
	secret := "ghp_" + strings.Repeat("X", 36)
	os.WriteFile(path, []byte("My voice. Accidental credential: "+secret), 0600)
	selected, err := Load(t.TempDir(), t.TempDir(), path)
	if err != nil || strings.Contains(selected.Text, secret) {
		t.Fatalf("style was not filtered: %v", err)
	}
}

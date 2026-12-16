package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltInPluginManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugins", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Schema  string `json:"schema"`
		Plugins []struct {
			Tool         string   `json:"tool"`
			Capabilities []string `json:"capabilities"`
		} `json:"plugins"`
	}
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Schema != "midden.plugin-manifest/v1" || len(manifest.Plugins) != 4 {
		t.Fatalf("invalid plugin manifest: %+v", manifest)
	}
	for _, entry := range manifest.Plugins {
		if entry.Tool == "" || len(entry.Capabilities) == 0 {
			t.Fatalf("manifest entry incomplete: %+v", entry)
		}
	}
}

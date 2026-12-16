package main

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEveryEmbeddedFrontendFilenameIsAStaticAsset(t *testing.T) {
	err := fs.WalkDir(webFiles, "web", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative := strings.TrimPrefix(path, "web/")
		route := "/" + relative
		if relative == "index.html" {
			route = "/"
		}
		if !staticAsset.MatchString(route) {
			t.Errorf("embedded frontend file %q is not admitted by staticAsset as %q", path, route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func testOptions(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	return Options{Data: filepath.Join(root, "data"), Core: "synthetic-core",
		CoreEnv: map[string]string{"MIDDEN_HOME": filepath.Join(root, "core-state")}}
}

// keyed adds the App's launch key, as the browser sends it.
func keyed(app *App, request *http.Request) *http.Request {
	request.AddCookie(&http.Cookie{Name: launchCookie, Value: app.key})
	return request
}

// pinnedKernelVersion is the Compa release the App ships, as the release
// contract pins it, so the tests follow the pin.
func pinnedKernelVersion(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "scripts", "release_contract.py"))
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^COMPA_VERSION = "([0-9][0-9A-Za-z.-]*)"$`).FindSubmatch(raw)
	if match == nil {
		t.Fatal("scripts/release_contract.py pins no COMPA_VERSION")
	}
	return string(match[1])
}

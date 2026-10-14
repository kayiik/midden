package main

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestLiveExtensionService runs the App's extension connection, its listing
// and Test tool calling against a real extension service: one live round of
// the model setup promises. MIDDEN_LIVE_EXTENSION names the service's
// address and MIDDEN_LIVE_EXTENSION_SECRET_FILE the file holding its secret,
// which is read and sent, never printed. It checks the first
// MIDDEN_LIVE_PER_PROVIDER models (default 2) of each provider that is ready
// without a sign-in, and reports every outcome; it changes nothing but its
// own temporary data, and needs no kernel.
func TestLiveExtensionService(t *testing.T) {
	address := os.Getenv("MIDDEN_LIVE_EXTENSION")
	if address == "" {
		t.Skip("set MIDDEN_LIVE_EXTENSION to an extension service's address for a live round")
	}
	secret := ""
	if path := os.Getenv("MIDDEN_LIVE_EXTENSION_SECRET_FILE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read the service's secret file: %v", err)
		}
		secret = strings.TrimSpace(string(raw))
	}
	perProvider := 2
	if n, err := strconv.Atoi(os.Getenv("MIDDEN_LIVE_PER_PROVIDER")); err == nil && n > 0 {
		perProvider = n
	}
	app := newTestApp(t)
	var bodies []string
	connected := callExtras(t, app, &bodies, http.MethodPut, "/api/models/extension", map[string]any{"url": address, "secret": secret})
	expectStatus(t, connected, http.StatusOK)
	listed := callExtras(t, app, &bodies, http.MethodGet, "/api/models/extension", nil)
	expectStatus(t, listed, http.StatusOK)
	if listed.value["error"] != nil {
		t.Fatalf("the listing says the service didn't answer: %v", listed.value["error"])
	}
	for _, raw := range listed.value["providers"].([]any) {
		view := raw.(map[string]any)
		t.Logf("provider %v (%v): credential %v, ready %v, sign-in methods %v", view["name"], view["provider"], view["credential"], view["ready"], view["signInMethods"])
	}
	state := callModels(t, app, "GET", "/api/models/state", nil)
	checked := 0
	for _, instance := range state.State.Instances {
		if instance.Source != "extension" || instance.State != instanceEnabled {
			continue
		}
		for i, model := range instance.Models {
			if i >= perProvider {
				break
			}
			reply := callModels(t, app, "POST", "/api/models/instances/"+instance.ID+"/check", map[string]string{"model": model.ID})
			bodies = append(bodies, reply.raw)
			t.Logf("check %s/%s: %s: %s", instance.ID, model.ID, reply.Status, reply.Message)
			checked++
		}
	}
	if secret != "" {
		for _, body := range bodies {
			if strings.Contains(body, secret) {
				t.Fatal("an answer carries the service's secret")
			}
		}
	}
	if checked == 0 {
		t.Log("no provider was ready without a sign-in, so no model was checked")
	}
}

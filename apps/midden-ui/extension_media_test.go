package main

import (
	"slices"
	"testing"

	core "github.com/kayiik/llmgw-core"
	"github.com/kayiik/llmgw-core/extension"
)

func TestExtensionMediaProvidersRemainAvailableWithoutBecomingChatDefaults(t *testing.T) {
	app := extensionTestApp(t)
	fake := newFakeExtensionService(t)
	fake.setProviders(func(providers []extension.ProviderInfo) []extension.ProviderInfo {
		for i := range providers {
			if providers[i].ID == "provider-f" {
				providers[i].Surfaces = []core.ModelSurface{core.ModelSurfaceAudioSpeech}
			}
		}
		return providers
	})
	connectFakeService(t, app, fake, nil)
	cfg := modelConfigOf(t, app)
	if extensionInstanceIndex(cfg, "ext-provider-f") < 0 {
		t.Fatal("declared speech provider was removed")
	}
	capabilities, err := app.mediaCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, model := range capabilities {
		if model.Target == "ext-provider-f/provider-f-model-1" {
			found = model.Ready && slices.Contains(model.Surfaces, string(core.ModelSurfaceAudioSpeech))
		}
	}
	if !found {
		t.Fatalf("declared media operation missing from capabilities: %+v", capabilities)
	}
	state, err := app.modelState()
	if err != nil {
		t.Fatal(err)
	}
	if state.DefaultModel == "ext-provider-f/provider-f-model-1" {
		t.Fatal("speech-only model became chat default")
	}
}

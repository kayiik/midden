package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchForwardsWorkspaceRepositoryAndAutomationFilters(t *testing.T) {
	var app App
	r := httptest.NewRequest("GET", "/api/core/find?q=release&tool=opencode&workspace=work&repo=sample&all=1", nil)
	request, err := app.coreFind(nil, r, "")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(request.args, " ")
	for _, want := range []string{"--workspace work", "--repo sample", "--all", "--tool opencode", "release"} {
		if !strings.Contains(args, want) {
			t.Errorf("arguments %q omit %q", args, want)
		}
	}
}

package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/cron"
)

func TestScheduledJobsUseThePinnedKernelSDKAndPreserveUnownedJobs(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("missing build information")
	}
	found := false
	for _, dep := range info.Deps {
		if dep.Path == "github.com/kayiik/compa" {
			found = true
			if dep.Version != "v"+pinnedKernelVersion(t) {
				t.Fatalf("SDK/kernel skew: %s", dep.Version)
			}
		}
	}
	if !found {
		t.Fatal("scheduler SDK not linked")
	}
	app := newTestApp(t)
	session, err := app.NewSession("Scheduled reports")
	if err != nil {
		t.Fatal(err)
	}
	store, err := app.jobStore()
	if err != nil {
		t.Fatal(err)
	}
	interval := int64(3600000)
	unowned, err := store.AddJob("Other channel", cron.CronSchedule{Kind: "every", EveryMS: &interval}, "Other work", "other", "someone")
	if err != nil {
		t.Fatal(err)
	}
	created := expectCore(t, app, "POST", "/api/jobs", map[string]any{"conversation": session.ID, "name": "Weekly digest", "message": "Use the report skill to save a cited weekly digest in reports, with sources and final checks.", "kind": "every", "everySeconds": 604800}, 200)
	job := created["job"].(map[string]any)
	id := job["id"].(string)
	if job["enabled"] != true {
		t.Fatal("created job is not enabled")
	}
	if list := list(t, expectCore(t, app, "GET", "/api/jobs", nil, 200), "jobs"); len(list) != 1 {
		t.Fatalf("unowned jobs leaked into controls: %v", list)
	}
	expectCore(t, app, "POST", "/api/jobs/"+id+"/enabled", map[string]any{"enabled": false}, 200)
	expectCore(t, app, "PUT", "/api/jobs/"+id, map[string]any{"conversation": session.ID, "name": "Weekday report", "message": "Write the selected report.", "kind": "cron", "expression": "0 9 * * 1-5", "timeZone": "UTC"}, 200)
	current := list(t, expectCore(t, app, "GET", "/api/jobs", nil, 200), "jobs")[0]
	if current["enabled"] != false || current["name"] != "Weekday report" {
		t.Fatalf("edit changed enabled state or lost name: %v", current)
	}
	expectCore(t, app, "POST", "/api/jobs/"+id+"/run", nil, 409)
	expectCore(t, app, "DELETE", "/api/jobs/"+unowned.ID, nil, 403)
	expectCore(t, app, "DELETE", "/api/jobs/"+id, nil, 200)
	store, err = app.jobStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.GetJob(unowned.ID); !ok {
		t.Fatal("unowned job was removed")
	}
}

func TestScheduledJobInvalidInputsDoNotCreateSchedules(t *testing.T) {
	app := newTestApp(t)
	session, _ := app.NewSession("Reports")
	for _, body := range []map[string]any{
		{"conversation": session.ID, "name": "Too frequent", "message": "Report", "kind": "every", "everySeconds": 1},
		{"conversation": "missing", "name": "No recipient", "message": "Report", "kind": "every", "everySeconds": 60},
		{"conversation": session.ID, "name": "Bad zone", "message": "Report", "kind": "cron", "expression": "0 9 * * *", "timeZone": "No/SuchZone"},
	} {
		expectCore(t, app, "POST", "/api/jobs", body, 400)
	}
	if jobs, err := app.readJobs(); err != nil || len(jobs) != 0 {
		t.Fatalf("invalid schedules persisted: %v, %v", jobs, err)
	}
}

func TestScheduledReportReachesItsConversationAndWorkspaceThroughTheRealKernel(t *testing.T) {
	executable := os.Getenv("MIDDEN_TEST_KERNEL")
	if executable == "" {
		t.Skip("pinned kernel required for scheduler delivery acceptance")
	}
	model, _ := kernelModel(t)
	opts := testOptions(t)
	opts.Kernel, opts.KernelVersion = executable, pinnedKernelVersion(t)
	app, err := NewApp(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	storeTestModel(t, app, model.URL+"/v1", "")
	session, _ := app.NewSession("Scheduled fixture report")
	expectCore(t, app, "POST", "/api/jobs", map[string]any{"conversation": session.ID, "name": "Fixture report", "message": "SCHEDULED-REPORT fixture. Save the synthetic report and report its path.", "kind": "at", "at": time.Now().Add(3 * time.Second).UTC().Format(time.RFC3339)}, 200)
	t.Setenv("MIDDEN_UI_TEST_KERNEL_HOOK", "1")
	setup := app.kernelSetup(os.Args[0])
	setup.Hook = []string{os.Args[0]}
	kernel, err := newKernelProcess(setup)
	if err != nil {
		t.Fatal(err)
	}
	app.attachKernel(kernel)
	events := watchEvents(app)
	kernel.Start()
	ctx, cancel := context.WithTimeout(context.Background(), kernelStartTimeout)
	defer cancel()
	if err := kernel.waitReady(ctx); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, func(event Event) bool { return event.Type == "reply" && event.SessionID == session.ID })
	file := filepath.Join(app.paths.Files, "reports", "scheduled-fixture.md")
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "Synthetic scheduled report") {
		t.Fatalf("scheduled artifact missing: %q, %v", data, err)
	}
	conversation, err := app.Session(session.ID)
	if err != nil || len(conversation.Messages) != 1 || !strings.Contains(conversation.Messages[0].Content, "scheduled-fixture.md") {
		t.Fatalf("scheduled delivery not scoped to conversation: %+v, %v", conversation, err)
	}
}

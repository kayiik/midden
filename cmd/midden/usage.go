package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
)

func runUsage(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "outcome" {
		return runUsageOutcome(args[1:], out)
	}
	if len(args) > 0 && args[0] == "activity" {
		return runUsageReport(args[1:], out, true)
	}
	if len(args) > 0 && args[0] == "summary" {
		return runUsageSummary(args[1:], out)
	}
	fs, service, asJSON := materialFlags("usage")
	tool := fs.String("tool", "", "source tool")
	id := fs.String("session", "", "exact source session id")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if *id == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage requires --tool and exact --session")
	}
	kind := core.Tool(*tool)
	if !core.KnownTool(kind) {
		return fmt.Errorf("unknown source tool")
	}
	a := adapter.FindWithRoots(kind, service.Roots)
	if a == nil || !a.Available() {
		return fmt.Errorf("source store unavailable")
	}
	sessions, err := a.Sessions(core.Scope{Tools: []core.Tool{kind}, IDs: []string{*id}, IncludeNoise: true})
	if err != nil && len(sessions) == 0 {
		return err
	}
	found := 0
	for _, s := range sessions {
		if s.ID == *id {
			warnVersion(s)
			found++
		}
	}
	if found != 1 {
		return fmt.Errorf("exact session unavailable or ambiguous")
	}
	reader, ok := a.(cost.Reader)
	if !ok {
		return fmt.Errorf("source does not expose recorded usage")
	}
	usage, err := reader.Usage(*id)
	if err != nil {
		return err
	}
	return emitMaterial(out, *asJSON, usage)
}

func runUsageOutcome(args []string, out io.Writer) error {
	fs, service, asJSON := materialFlags("usage outcome")
	name := fs.String("name", "", "outcome name")
	days := fs.Int("days", 7, "recorded calls in the last N UTC calendar days (0 for all)")
	workspace := fs.String("workspace", "", "workspace substring filter")
	repo := fs.String("repo", "", "repository substring filter")
	tool := fs.String("tool", "", "source harness")
	all := fs.Bool("all", false, "include automated sessions")
	scan := fs.Int("scan", 300, "maximum sessions to inspect")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if strings.TrimSpace(*name) == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage outcome requires --name and no positional arguments")
	}
	if *days < 0 || *days > 3650 || *scan < 1 || *scan > 10000 {
		return fmt.Errorf("invalid usage outcome scope")
	}
	scope := core.Scope{Workspace: *workspace, Repo: *repo, IncludeNoise: *all}
	if *tool != "" {
		if !core.KnownTool(core.Tool(*tool)) {
			return fmt.Errorf("unknown source tool")
		}
		scope.Tools = []core.Tool{core.Tool(*tool)}
	}
	sessions, diagnostics := adapter.CollectWithRoots(scope, service.Roots)
	skipped := max(len(sessions)-*scan, 0)
	if len(sessions) > *scan {
		sessions = sessions[:*scan]
	}
	since := time.Time{}
	if *days > 0 {
		now := time.Now().UTC()
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -*days)
	}
	observations := []cost.Observation{}
	for _, session := range sessions {
		reader, ok := adapter.FindWithRoots(session.Tool, service.Roots).(cost.EventReader)
		if !ok {
			continue
		}
		events, err := reader.UsageEvents(session)
		if err != nil {
			continue
		}
		for _, event := range events {
			if !since.IsZero() && !event.At.IsZero() && event.At.Before(since) {
				continue
			}
			observations = append(observations, cost.Observation{Session: session, Event: event})
		}
	}
	report := cost.Outcome(*name, observations)
	return emitMaterial(out, *asJSON, struct {
		cost.OutcomeReport
		SessionsSkipped int  `json:"source_sessions_skipped"`
		Partial         bool `json:"partial"`
	}{
		OutcomeReport:   report,
		SessionsSkipped: skipped,
		Partial:         len(diagnostics) > 0,
	})
}

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/redact"
)

func runUsageSummary(args []string, out io.Writer) error {
	return runUsageReport(args, out, false)
}

func runUsageReport(args []string, out io.Writer, activity bool) error {
	name := "usage summary"
	if activity {
		name = "usage activity"
	}
	fs, service, asJSON := materialFlags(name)
	days := fs.Int("days", 7, "recorded calls in the last N UTC calendar days (0 for all)")
	workspace := fs.String("workspace", "", "workspace substring filter")
	repo := fs.String("repo", "", "repository substring filter")
	tool := fs.String("tool", "", "source harness")
	all := fs.Bool("all", false, "include automated sessions")
	scan := fs.Int("scan", 300, "maximum sessions to inspect")
	limit := fs.Int("limit", 20, "maximum summary rows (1..100)")
	offset := fs.Int("offset", 0, "summary row offset")
	gap := fs.Int("gap-minutes", 5, "activity grouping gap, 1..60 minutes; observed spans are not hours worked")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 || *days < 0 || *days > 3650 || *scan < 1 || *scan > 10000 || *limit < 1 || *limit > 100 || *offset < 0 || *gap < 1 || *gap > 60 {
		return fmt.Errorf("invalid usage summary scope or bounds")
	}
	scope := core.Scope{Workspace: *workspace, Repo: *repo, IncludeNoise: *all}
	if *tool != "" {
		if !core.KnownTool(core.Tool(*tool)) {
			return fmt.Errorf("unknown source tool")
		}
		scope.Tools = []core.Tool{core.Tool(*tool)}
	}
	sessions, diagnostics := adapter.CollectWithRoots(scope, service.Roots)
	warnings := []string{}
	for _, err := range diagnostics {
		warnings = append(warnings, err.Error())
	}
	compatibilitySessions := []core.Session{}
	skipped := max(len(sessions)-*scan, 0)
	if len(sessions) > *scan {
		sessions = sessions[:*scan]
	}
	observations := []cost.Observation{}
	missing := 0
	for _, session := range sessions {
		if _, warning := session.Compatibility(); warning != "" {
			compatibilitySessions = append(compatibilitySessions, session)
		}
		reader, ok := adapter.FindWithRoots(session.Tool, service.Roots).(cost.EventReader)
		if !ok {
			missing++
			continue
		}
		events, err := reader.UsageEvents(session)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s session %s: %v", session.Tool, session.ID, err))
			missing++
			continue
		}
		if len(events) == 0 {
			missing++
		}
		for _, e := range events {
			e.Model = redact.Text(e.Model).Text
			observations = append(observations, cost.Observation{Session: material.RedactSession(session), Event: e})
		}
	}
	warnings = append(warnings, deduplicateCompatibilityWarnings(compatibilitySessions)...)
	since := time.Time{}
	if *days > 0 {
		now := time.Now().UTC()
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -*days)
	}
	for i := range warnings {
		warnings[i] = core.Truncate(redact.Text(warnings[i]).Text, 500)
	}
	warningsOmitted := max(0, len(warnings)-16)
	if len(warnings) > 16 {
		warnings = warnings[:16]
	}
	if activity {
		rows, undated := cost.Activity(observations, since, time.Duration(*gap)*time.Minute)
		if *offset > len(rows) {
			return fmt.Errorf("offset exceeds activity intervals")
		}
		end := min(*offset+*limit, len(rows))
		report := map[string]any{"intervals": rows[*offset:end], "total": len(rows), "offset": *offset, "undated_calls": undated, "sessions_scanned": len(sessions), "sessions_skipped": skipped,
			"partial": skipped > 0 || missing > 0 || len(diagnostics) > 0, "sessions_without_usage": missing, "warnings": warnings, "warnings_omitted": warningsOmitted, "gap_minutes": *gap,
			"notice": "Recorded model-call timestamps only. Gaps may contain unrelated or unrecorded work; observed spans are not continuous activity, attention or hours worked. Undated calls remain unattributed."}
		for {
			if end < len(rows) {
				report["next_offset"] = end
			} else {
				delete(report, "next_offset")
			}
			raw, _ := json.Marshal(report)
			if len(raw) <= 16<<10 {
				break
			}
			if end <= *offset+1 {
				return fmt.Errorf("activity metadata exceeds inline bound")
			}
			end--
			report["intervals"] = rows[*offset:end]
		}
		return emitMaterial(out, *asJSON, report)
	}
	rows := cost.Summarize(observations, since)
	total := len(rows)
	if *offset > total {
		return fmt.Errorf("offset exceeds summary rows")
	}
	end := min(*offset+*limit, total)
	var next *int
	if end < total {
		next = &end
	}
	report := struct {
		Rows            []cost.SummaryRow `json:"rows"`
		Total           int               `json:"total"`
		Offset          int               `json:"offset"`
		NextOffset      *int              `json:"next_offset,omitempty"`
		Scanned         int               `json:"sessions_scanned"`
		Skipped         int               `json:"sessions_skipped"`
		Missing         int               `json:"sessions_without_usage"`
		Partial         bool              `json:"partial"`
		TimeBasis       string            `json:"time_basis"`
		Warnings        []string          `json:"warnings"`
		WarningsOmitted int               `json:"warnings_omitted"`
	}{rows[*offset:end], total, *offset, next, len(sessions), skipped, missing, skipped > 0 || len(diagnostics) > 0 || len(warnings) > 0, "recorded_call_timestamp; UTC weeks start Monday; undated calls remain separate", warnings, warningsOmitted}
	if *asJSON {
		for {
			raw, _ := json.Marshal(report)
			if len(raw) <= 16<<10 {
				break
			}
			if end <= *offset+1 {
				return fmt.Errorf("summary metadata exceeds inline bound")
			}
			end--
			report.Rows = rows[*offset:end]
			pageNext := end
			report.NextOffset = &pageNext
		}
		return emitMaterial(out, true, report)
	}
	for _, row := range report.Rows {
		fmt.Fprintf(out, "%s  %s  %s/%s  %d calls  input %d  output %d  cost missing on %d calls\n", row.Week, row.Project, row.Tool, row.Model, row.Calls, row.InputTokens, row.OutputTokens, row.CallsWithoutCost)
	}
	for _, warning := range warnings {
		fmt.Fprintf(out, "warning: %s\n", warning)
	}
	return nil
}

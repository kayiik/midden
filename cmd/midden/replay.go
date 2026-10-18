package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/replay"
)

func runReplay(args []string, out io.Writer) error {
	fs, service, asJSON := materialFlags("replay")
	collection := fs.String("collection", "", "verified collection to replay")
	viewID := fs.String("view", "", "pinned source view to replay")
	tool := fs.String("tool", "", "source tool: "+core.ToolNames())
	session := fs.String("session", "", "exact source session id")
	destination := fs.String("out", "", "new .cast, .gif or .mp4 file (plus .replay.json metadata)")
	limit := fs.Int("limit", 120, "maximum selected records (1..200)")
	chars := fs.Int("chars", 2000, "characters per window when opening a source (80..8192)")
	includeTools := fs.Bool("include-tools", true, "include recorded tool calls/output when opening a source")
	font := fs.String("font", "", "local monospace font for GIF/MP4 (otherwise use a system font)")
	var ids repeatedStrings
	fs.Var(&ids, "record", "select an exact retained record/window id (repeatable)")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 || *destination == "" || *limit < 1 || *limit > replay.MaxRecords || len(ids) > replay.MaxRecords || *chars < 80 || *chars > material.MaxChars {
		return fmt.Errorf("usage: midden replay --collection DIR | --view ID | --tool TOOL --session ID --out NEW.cast|gif|mp4 [--record ID] [--limit 1..200]")
	}
	ext := strings.ToLower(filepath.Ext(*destination))
	if ext != ".cast" && ext != ".gif" && ext != ".mp4" {
		return fmt.Errorf("replay output must end in .cast, .gif or .mp4")
	}
	metadata := *destination + ".replay.json"
	for _, path := range []string{*destination, metadata} {
		if err := service.CheckDestination(path); err != nil {
			return err
		}
		// An imported evidence pack is another read-only input directory.
		if *collection != "" {
			if err := adapter.CheckDestination(path, adapter.Roots{Claude: *collection, Strict: true}); err != nil {
				return err
			}
		}
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("replay output already exists: %s", path)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	state, err := filepath.Abs(service.State)
	if err != nil {
		return err
	}
	service.State = state
	choices := 0
	for _, chosen := range []bool{*collection != "", *viewID != "", *tool != "" || *session != ""} {
		if chosen {
			choices++
		}
	}
	if choices != 1 {
		return fmt.Errorf("select one collection, one pinned view, or an exact tool/session pair")
	}
	var rows []material.Record
	report := replay.Report{Schema: "midden.replay/v1", Path: filepath.Base(*destination), Timing: replay.Timing, Warnings: []string{}}
	if *collection != "" {
		var manifest material.CollectionManifest
		rows, manifest, err = material.ReadCollectionWithManifest(*collection)
		if err != nil {
			return err
		}
		report.Selection, report.CollectionDigest, report.Warnings = "verified collection order", manifest.RecordsDigest, manifest.Warnings
	} else {
		var view material.View
		var err error
		if *viewID != "" {
			view, err = service.Read(*viewID, material.ReadOptions{})
		} else {
			view, err = service.Open(material.Source{Tool: core.Tool(*tool), ID: *session}, material.ReadOptions{Limit: *limit, Chars: *chars, IncludeTools: *includeTools})
		}
		if err != nil {
			return err
		}
		rows = view.Records
		report.Selection, report.ViewID, report.Warnings = view.Selection, view.ID, view.Warnings
		report.Partial = view.TotalRecords > int64(len(rows))
	}
	report.Available = len(rows)
	if len(ids) > 0 {
		wanted, found := map[string]bool{}, map[string]bool{}
		for _, id := range ids {
			wanted[id] = true
		}
		selected := []material.Record{}
		for _, row := range rows {
			if wanted[row.ID] {
				selected = append(selected, row)
				found[row.ID] = true
			}
		}
		if len(found) != len(wanted) {
			return fmt.Errorf("selected record is absent from the retained evidence; read or select its source window first")
		}
		rows = selected
	}
	if len(rows) > *limit {
		rows = rows[:*limit]
	}
	report.Partial = report.Partial || len(rows) < report.Available
	digests := map[string]bool{}
	for _, row := range rows {
		report.RecordIDs = append(report.RecordIDs, row.ID)
		digests[row.Reference.SourceDigest] = true
		report.Partial = report.Partial || row.Clipped
	}
	for digest := range digests {
		report.SourceDigests = append(report.SourceDigests, digest)
	}
	sort.Strings(report.SourceDigests)
	screens, err := replay.Timeline(rows)
	if err != nil {
		return err
	}
	report.Records, report.Duration = len(rows), replay.Duration(screens)
	report.Metadata = filepath.Base(metadata)
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return fmt.Errorf("replay metadata exceeds 1 MiB; narrow the selection")
	}
	// Claim the metadata before starting expensive rendering; exclusive creation
	// also closes the preflight race. Clean up only the file this call owns.
	if err := os.MkdirAll(filepath.Dir(metadata), 0700); err != nil {
		return err
	}
	sidecar, err := os.OpenFile(metadata, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	owned, err := sidecar.Stat()
	if err != nil {
		sidecar.Close()
		return err
	}
	complete := false
	defer func() {
		sidecar.Close()
		if !complete {
			if now, e := os.Lstat(metadata); e == nil && os.SameFile(owned, now) {
				os.Remove(metadata)
			}
		}
	}()
	if ext == ".cast" {
		var data bytes.Buffer
		if err := replay.Cast(&data, screens, report); err != nil {
			return err
		}
		if err := writeCLIFile(*destination, data.Bytes()); err != nil {
			return err
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := replay.Render(ctx, screens, *destination, *font); err != nil {
			return err
		}
	}
	if _, err := sidecar.Write(append(raw, '\n')); err != nil {
		return fmt.Errorf("replay saved, but metadata could not be written: %w", err)
	}
	if err := sidecar.Close(); err != nil {
		return err
	}
	complete = true
	// The sidecar and cast retain every id; keep the inline response bounded.
	report.Path, report.Metadata, report.RecordIDs, report.SourceDigests = *destination, metadata, nil, nil
	report.Warnings = []string{"See replay metadata for source warnings, exact record ids and digests. Selection/redaction is not privacy clearance; check the artifact and evidence before sharing."}
	return emitMaterial(out, *asJSON, report)
}

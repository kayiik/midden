package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kayiik/midden/internal/redact"
	"github.com/kayiik/midden/internal/sharesafe"
)

var errShareReview = errors.New("sharing review has unresolved findings or uninspected files")

func runShareSafe(args []string, out io.Writer) error {
	fs, service, asJSON := materialFlags("share-safe")
	policyPath := fs.String("policy", "", "JSON policy containing private_names and category-specific allow lists")
	limit := fs.Int("limit", 20, "findings per page (1..40)")
	offset := fs.Int("offset", 0, "finding offset")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() == 0 || fs.NArg() > 32 || *limit < 1 || *limit > 40 || *offset < 0 {
		return fmt.Errorf("share-safe requires 1..32 input paths, limit 1..40 and non-negative offset")
	}
	var policy sharesafe.Policy
	if *policyPath == "" {
		for _, path := range []string{"midden-share-safe.json", filepath.Join(service.State, "share-safe.json")} {
			if _, err := os.Stat(path); err == nil {
				*policyPath = path
				break
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
	if *policyPath != "" {
		file, err := os.Open(*policyPath)
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
		file.Close()
		if err != nil || len(raw) > 64<<10 {
			return fmt.Errorf("share-safe policy exceeds its readable limit")
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&policy); err != nil {
			return fmt.Errorf("invalid share-safe policy JSON or field types")
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			return fmt.Errorf("share-safe policy must contain one JSON document")
		}
		if len(policy.PrivateNames) > 100 {
			return fmt.Errorf("a policy holds at most 100 private names")
		}
		for _, name := range policy.PrivateNames {
			if len(name) > 512 {
				return fmt.Errorf("a private name exceeds 512 bytes")
			}
		}
	}
	type finding struct {
		Path string `json:"path"`
		sharesafe.Finding
	}
	report := struct {
		Findings            []finding `json:"findings"`
		Uninspected         []string  `json:"uninspected"`
		Scanned             int       `json:"files_scanned"`
		Total               int       `json:"findings_detected"`
		Offset              int       `json:"offset"`
		NextOffset          *int      `json:"next_offset,omitempty"`
		UninspectedObserved int       `json:"uninspected_observed"`
		NeedsReview         bool      `json:"needs_review"`
		Partial             bool      `json:"partial"`
		Notice              string    `json:"notice"`
	}{Findings: []finding{}, Uninspected: []string{}, Notice: "Pattern scan only. Review the cited locations and uninspected media; no finding value is printed."}
	var bytesRead int64
	entries := 0
	uninspected := func(label string) {
		report.UninspectedObserved++
		if len(report.Uninspected) < 20 {
			report.Uninspected = append(report.Uninspected, label)
		}
	}
	textTypes := map[string]bool{".md": true, ".txt": true, ".html": true, ".htm": true, ".json": true, ".jsonl": true, ".yaml": true, ".yml": true, ".csv": true, ".svg": true, ".srt": true, ".vtt": true, ".mmd": true, ".cast": true}
	for inputIndex, root := range fs.Args() {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			entries++
			label := fmt.Sprintf("input-%d/%s", inputIndex+1, filepath.Base(root))
			if path != root {
				relative, _ := filepath.Rel(root, path)
				label += "/" + filepath.ToSlash(relative)
			}
			label = redact.Text(label).Text
			if entries > 2000 {
				uninspected("directory entry budget reached; narrow the input paths")
				report.Partial = true
				return filepath.SkipAll
			}
			if walkErr != nil {
				uninspected(label + " (unreadable)")
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				uninspected(label + " (link)")
				return nil
			}
			if entry.IsDir() {
				if path != root && strings.HasPrefix(entry.Name(), ".") {
					uninspected(label + " (hidden folder)")
					return filepath.SkipDir
				}
				return nil
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() || !textTypes[strings.ToLower(filepath.Ext(path))] || info.Size() > 8<<20 || bytesRead+info.Size() > 64<<20 || report.Scanned >= 100 {
				uninspected(label)
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				uninspected(label)
				return nil
			}
			raw, err := io.ReadAll(io.LimitReader(file, (8<<20)+1))
			file.Close()
			if err != nil || len(raw) > 8<<20 {
				uninspected(label)
				return nil
			}
			bytesRead += int64(len(raw))
			report.Scanned++
			found := sharesafe.Scan(string(raw), policy)
			if len(found) >= sharesafe.MaxFindings {
				report.Partial = true
			}
			for _, f := range found {
				// Apply image approvals after accounting for the scan limit.
				if f.ImageURISHA256 != "" && slices.Contains(policy.ReviewedImageURISHA256, f.ImageURISHA256) {
					continue
				}
				report.Findings = append(report.Findings, finding{label, f})
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	report.Total = len(report.Findings)
	report.Partial = report.Partial || len(report.Uninspected) > 0
	report.NeedsReview = report.Total > 0 || report.Partial
	if *offset > report.Total {
		return fmt.Errorf("offset exceeds findings")
	}
	end := min(*offset+*limit, report.Total)
	if end < report.Total {
		report.NextOffset = &end
	}
	report.Findings = report.Findings[*offset:end]
	report.Offset = *offset
	if *asJSON {
		for len(report.Findings) > 1 {
			raw, _ := json.Marshal(report)
			if len(raw) < 16<<10 {
				break
			}
			end--
			report.NextOffset = &end
			report.Findings = report.Findings[:len(report.Findings)-1]
		}
		if err := emitMaterial(out, true, report); err != nil {
			return err
		}
	} else {
		for _, f := range report.Findings {
			fmt.Fprintf(out, "%s:%d:%d %s/%s — %s\n", f.Path, f.Line, f.Column, f.Category, f.Rule, f.Fix)
		}
		fmt.Fprintf(out, "%d file(s) scanned; %d finding(s); %d uninspected. %s\n", report.Scanned, report.Total, len(report.Uninspected), report.Notice)
	}
	if report.NeedsReview {
		return errShareReview
	}
	return nil
}

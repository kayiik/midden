// Package replay makes model-free, normalised terminal replays of evidence.
package replay

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/redact"
)

const (
	MaxRecords = 200
	MaxScreens = 600
	Timing     = "Record order is preserved. Recorded positive gaps are clamped to 200ms..2s; missing/reversed timestamps and continued pages use 200ms. Final frame holds for 1s. GIF/MP4 timing is quantised to 20fps. This is a normalised evidence replay, not original terminal input or hours worked."
)

type Screen struct {
	At   float64
	Text string
}

type Report struct {
	Schema           string   `json:"schema"`
	Path             string   `json:"path"`
	Records          int      `json:"records_replayed"`
	Available        int      `json:"selected_records_available"`
	Partial          bool     `json:"partial"`
	Selection        string   `json:"selection"`
	Duration         float64  `json:"duration_seconds"`
	RecordIDs        []string `json:"record_ids,omitempty"`
	SourceDigests    []string `json:"source_digests,omitempty"`
	CollectionDigest string   `json:"collection_digest,omitempty"`
	ViewID           string   `json:"view_id,omitempty"`
	Metadata         string   `json:"metadata,omitempty"`
	Timing           string   `json:"timing"`
	Warnings         []string `json:"warnings"`
}

var csi = regexp.MustCompile(`(?:\x1b\[|\x{009b})[0-?]*[ -/]*[@-~]`)
var osc = regexp.MustCompile(`(?s)(?:\x1b\]|\x{009d}).*?(?:\x07|\x1b\\|\x{009c}|$)`)

func visible(text string) string {
	text = osc.ReplaceAllString(text, "")
	text = csi.ReplaceAllString(text, "")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, text)
}

// Timeline paginates long records instead of silently dropping their first
// lines. Each screen fits the cast's 110x30 viewport. It never executes text.
func Timeline(records []material.Record) ([]Screen, error) {
	if len(records) == 0 || len(records) > MaxRecords {
		return nil, fmt.Errorf("replay requires 1..%d selected records", MaxRecords)
	}
	result := []Screen{}
	at, totalBytes := 0.0, 0
	var previous time.Time
	for i, record := range records {
		totalBytes += len(record.Text)
		if totalBytes > 2<<20 || len(record.Text) > material.MaxCollectionRecordBytes {
			return nil, fmt.Errorf("replay text exceeds 2 MiB total or 1 MiB per record; narrow the selection")
		}
		if i > 0 {
			gap := 0.2
			if !previous.IsZero() && record.Time.After(previous) {
				gap = max(0.2, min(record.Time.Sub(previous).Seconds(), 2))
			}
			at += gap
		}
		previous = record.Time
		role := record.Role
		if role == "" {
			role = record.Kind
		}
		label := []rune(visible(redact.Text(strings.ToUpper(role) + " " + record.ID).Text))
		label = []rune(strings.NewReplacer("\n", " ", "\t", " ").Replace(string(label)))
		if len(label) > 94 {
			label = label[:94]
		}
		lines := []string{}
		for _, line := range strings.Split(visible(redact.Text(record.Text).Text), "\n") {
			runes := []rune(strings.ReplaceAll(line, "\t", "    "))
			for len(runes) > 110 {
				lines = append(lines, string(runes[:110]))
				runes = runes[110:]
			}
			lines = append(lines, string(runes))
		}
		for page := 0; len(lines) > 0; page++ {
			if len(result) >= MaxScreens {
				return nil, fmt.Errorf("replay exceeds %d screens; narrow the selection", MaxScreens)
			}
			if page > 0 {
				at += 0.2
			}
			n := min(26, len(lines))
			header := "[" + string(label) + "]"
			if page > 0 {
				header += " (continued)"
			}
			result = append(result, Screen{at, header + "\n\n" + strings.Join(lines[:n], "\n")})
			lines = lines[n:]
		}
	}
	return result, nil
}

func Duration(screens []Screen) float64 {
	if len(screens) == 0 {
		return 0
	}
	return screens[len(screens)-1].At + 1
}

func Cast(out io.Writer, screens []Screen, report Report) error {
	header := map[string]any{"version": 2, "width": 110, "height": 30, "title": "Midden evidence replay",
		"env": map[string]string{"TERM": "xterm-256color"}, "midden": report}
	encoder := json.NewEncoder(out)
	if err := encoder.Encode(header); err != nil {
		return err
	}
	for _, screen := range screens {
		body := "\x1b[2J\x1b[H" + strings.ReplaceAll(screen.Text, "\n", "\r\n")
		if err := encoder.Encode([]any{screen.At, "o", body}); err != nil {
			return err
		}
	}
	return encoder.Encode([]any{Duration(screens), "o", ""})
}

// Package media validates portable evidence-linked requests for local media
// tools. Models and remote generation belong to the caller's host, not Core.
package media

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/redact"
)

const VideoSchema = "midden.narrated-video/v1"

type Slide struct {
	ID      string   `json:"id"`
	Video   string   `json:"video"`
	In      float64  `json:"in_seconds"`
	Out     float64  `json:"out_seconds"`
	Script  string   `json:"script"`
	Notes   string   `json:"notes,omitempty"`
	Records []string `json:"records"`
}

type Manifest struct {
	Schema  string  `json:"schema"`
	Sources string  `json:"sources"`
	Audio   string  `json:"audio"`
	Slides  []Slide `json:"slides"`
}

type Plan struct {
	Manifest      Manifest `json:"manifest"`
	Duration      float64  `json:"duration_seconds"`
	SourcesDigest string   `json:"sources_digest"`
	Root          string   `json:"-"`
}

func Load(path string) (Plan, error) {
	var plan Plan
	file, err := os.Open(path)
	if err != nil {
		return plan, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 64<<10 {
		return plan, fmt.Errorf("video manifest must be a regular file of at most 64 KiB")
	}
	decoder := json.NewDecoder(io.LimitReader(file, (64<<10)+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan.Manifest); err != nil {
		return plan, fmt.Errorf("invalid video manifest: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return plan, fmt.Errorf("video manifest must contain one JSON document")
	}
	plan.Root, err = filepath.Abs(filepath.Dir(path))
	if err != nil {
		return plan, err
	}
	plan.Root, err = filepath.EvalSymlinks(plan.Root)
	if err != nil {
		return plan, err
	}
	m := plan.Manifest
	if m.Schema != VideoSchema || len(m.Slides) < 1 || len(m.Slides) > 32 {
		return plan, fmt.Errorf("video requires schema %s and 1..32 slides", VideoSchema)
	}
	sources, err := plan.localPath(m.Sources)
	if err != nil {
		return plan, err
	}
	rows, manifest, err := material.ReadCollectionWithManifest(sources)
	if err != nil {
		return plan, err
	}
	plan.SourcesDigest = manifest.RecordsDigest
	known := map[string]bool{}
	for _, row := range rows {
		known[row.ID] = true
	}
	seen := map[string]bool{}
	for i, slide := range m.Slides {
		if strings.TrimSpace(slide.ID) == "" || len(slide.ID) > 100 || seen[slide.ID] || len(slide.Script) > 8000 || strings.TrimSpace(slide.Script) == "" || len(slide.Notes) > 8000 {
			return plan, fmt.Errorf("video needs unique nonempty slide IDs and bounded editable scripts/notes")
		}
		seen[slide.ID] = true
		if !map[string]bool{".mp4": true, ".webm": true, ".mov": true, ".mkv": true}[strings.ToLower(filepath.Ext(slide.Video))] {
			return plan, fmt.Errorf("each slide must reference a local MP4, WebM, MOV or MKV video segment")
		}
		plan.Manifest.Slides[i].Script = redact.Text(slide.Script).Text
		plan.Manifest.Slides[i].Notes = redact.Text(slide.Notes).Text
		if math.IsNaN(slide.In) || math.IsInf(slide.In, 0) || math.IsNaN(slide.Out) || math.IsInf(slide.Out, 0) || slide.In < 0 || slide.Out <= slide.In || slide.Out > 3600 {
			return plan, fmt.Errorf("video slide has invalid source timing")
		}
		plan.Duration += slide.Out - slide.In
		if len(slide.Records) < 1 || len(slide.Records) > 16 {
			return plan, fmt.Errorf("each video slide requires 1..16 exact source record IDs")
		}
		for _, id := range slide.Records {
			if !known[id] {
				return plan, fmt.Errorf("video slide references an absent evidence record")
			}
		}
	}
	if plan.Duration > 600 {
		return plan, fmt.Errorf("narrated video is bounded to ten minutes")
	}
	if !map[string]bool{".wav": true, ".mp3": true, ".m4a": true, ".ogg": true, ".flac": true, ".opus": true}[strings.ToLower(filepath.Ext(m.Audio))] {
		return plan, fmt.Errorf("narration must reference a local WAV, MP3, M4A, Ogg, FLAC or Opus file")
	}
	// Probe/render uses these exact bounded files, not remote references.
	for _, name := range append([]string{m.Audio}, videoNames(m.Slides)...) {
		file, err := plan.openAsset(name)
		if err != nil {
			return plan, err
		}
		file.Close()
	}
	return plan, nil
}

func videoNames(slides []Slide) []string {
	result := []string{}
	for _, slide := range slides {
		result = append(result, slide.Video)
	}
	return result
}

func (p Plan) localPath(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", fmt.Errorf("media paths must be project-relative local paths")
	}
	path, err := filepath.EvalSymlinks(filepath.Join(p.Root, filepath.FromSlash(name)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(p.Root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("media path escapes its project")
	}
	return path, nil
}

func (p Plan) openAsset(name string) (*os.File, error) {
	if _, err := p.localPath(name); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 || stat.Size() > 128<<20 {
		file.Close()
		return nil, fmt.Errorf("media asset must be a nonempty regular file of at most 128 MiB")
	}
	return file, nil
}

// Request returns the inspected local-only video_compose protocol. Staging can
// replace root with its private copy; no transcript becomes command syntax.
func (p Plan) Request(root, out string) map[string]any {
	cuts := []map[string]any{}
	for _, slide := range p.Manifest.Slides {
		cuts = append(cuts, map[string]any{"id": slide.ID, "source": filepath.Join(root, filepath.FromSlash(slide.Video)), "in_seconds": slide.In, "out_seconds": slide.Out})
	}
	return map[string]any{"operation": "compose", "edit_decisions": map[string]any{"render_runtime": "ffmpeg", "cuts": cuts},
		"audio_path": filepath.Join(root, filepath.FromSlash(p.Manifest.Audio)), "output_path": out, "timeout_seconds": 110}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/media"
)

func runVideo(args []string, out io.Writer) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, "Usage: midden video plan|render MANIFEST --out NEW_FILE\nplan: --video-out NEW.mp4; render: --pipeline EXECUTABLE\nUse plan --help or render --help for all flags.")
		return err
	}
	if len(args) == 0 || args[0] != "plan" && args[0] != "render" {
		return fmt.Errorf("usage: midden video plan|render MANIFEST --out NEW_FILE [--video-out NEW.mp4 | --pipeline EXECUTABLE]")
	}
	action := args[0]
	fs, service, asJSON := materialFlags("video " + action)
	destination := fs.String("out", "", "new request JSON (plan) or narrated MP4 (render)")
	videoOut := fs.String("video-out", "", "new video destination written into a planned request")
	pipeline := fs.String("pipeline", "", "explicit local video toolkit executable (render)")
	if err := fs.Parse(reorderArgs(fs, args[1:])); err != nil {
		return err
	}
	if fs.NArg() != 1 || *destination == "" || action == "plan" && (*videoOut == "" || *pipeline != "") || action == "render" && (*pipeline == "" || *videoOut != "") {
		return fmt.Errorf("plan needs MANIFEST --out NEW.json --video-out NEW.mp4; render needs MANIFEST --out NEW.mp4 --pipeline EXECUTABLE")
	}
	if action == "plan" && (strings.ToLower(filepath.Ext(*destination)) != ".json" || strings.ToLower(filepath.Ext(*videoOut)) != ".mp4") || action == "render" && strings.ToLower(filepath.Ext(*destination)) != ".mp4" {
		return fmt.Errorf("video plan writes .json targeting .mp4; video render writes .mp4")
	}
	paths := []string{*destination, *destination + ".video.json"}
	if action == "plan" {
		paths = append(paths, *videoOut)
	}
	for _, path := range paths {
		if err := service.CheckDestination(path); err != nil {
			return err
		}
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("video output already exists: %s", path)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	plan, err := media.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := adapter.CheckDestination(path, adapter.Roots{Claude: filepath.Join(plan.Root, filepath.FromSlash(plan.Manifest.Sources)), Strict: true}); err != nil {
			return err
		}
	}
	metadata := paths[1]
	if err := os.MkdirAll(filepath.Dir(metadata), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(metadata, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	owned, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	complete := false
	defer func() {
		file.Close()
		if !complete {
			if now, e := os.Lstat(metadata); e == nil && os.SameFile(owned, now) {
				os.Remove(metadata)
			}
		}
	}()
	warnings := []string{"Citations identify selected evidence, not independently verified claims. Retain editable assets, sources and a final artifact receipt; review the audio and frames before sharing."}
	if action == "plan" {
		video, err := filepath.Abs(*videoOut)
		if err != nil {
			return err
		}
		raw, err := json.MarshalIndent(plan.Request(plan.Root, video), "", "  ")
		if err != nil {
			return err
		}
		if err := writeCLIFile(*destination, append(raw, '\n')); err != nil {
			return err
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		pipelineWarnings, err := media.Render(ctx, plan, *pipeline, *destination)
		if err != nil {
			return err
		}
		warnings = append(warnings, pipelineWarnings...)
	}
	raw, err := json.MarshalIndent(map[string]any{"schema": "midden.video-output/v1", "action": action, "evidence": plan, "warnings": warnings}, "", "  ")
	if err != nil {
		return err
	}
	if _, err := file.Write(append(raw, '\n')); err != nil {
		return fmt.Errorf("output saved, but video metadata could not be written: %w", err)
	}
	if err := file.Close(); err != nil {
		return err
	}
	complete = true
	return emitMaterial(out, *asJSON, map[string]any{"path": *destination, "metadata": metadata, "action": action, "slides": len(plan.Manifest.Slides), "duration_seconds": plan.Duration, "sources_digest": plan.SourcesDigest, "warning_count": len(warnings), "warnings": []string{"See video metadata for the retained evidence and full warnings; planning is not playback or speech verification."}})
}

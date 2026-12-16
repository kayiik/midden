package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReplayUnavailableRendererAndExistingOutput(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "existing.mp4")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Render(context.Background(), []Screen{{Text: "x"}}, existing, ""); err == nil {
		t.Fatal("overwrote existing output")
	}
	if got, _ := os.ReadFile(existing); string(got) != "keep" {
		t.Fatal("changed existing file")
	}
	t.Setenv("PATH", root)
	out := filepath.Join(root, "not-created", "new.mp4")
	if err := Render(context.Background(), []Screen{{Text: "x"}}, out, ""); err == nil || !strings.Contains(err.Error(), "FFmpeg") {
		t.Fatalf("missing renderer: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatal("created output directory before checking renderer")
	}
}

func TestReplayFFmpegDecodesGIFAndMP4(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " required for renderer acceptance")
		}
	}
	if _, err := readFont(""); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root := t.TempDir()
	if retained := os.Getenv("MIDDEN_CHECK_ARTIFACTS"); retained != "" {
		if !filepath.IsAbs(retained) {
			t.Fatal("check artifacts must be absolute")
		}
		root = filepath.Join(retained, "replay")
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		t.Log("Retained renderer files:", root)
	}
	screens := []Screen{{0, "FIRST: literal %{metadata:secret}; 'quotes' [brackets] \\ backslash"}, {0.2, "SECOND: recorded commands are displayed, never run"}}
	for _, ext := range []string{".gif", ".mp4"} {
		path := filepath.Join(root, "replay with spaces"+ext)
		if err := Render(ctx, screens, path, ""); err != nil {
			t.Fatal(err)
		}
		probe := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", path)
		raw, err := probe.Output()
		if err != nil {
			t.Fatal(err)
		}
		var info struct {
			Streams []struct {
				CodecType     string `json:"codec_type"`
				Width, Height int
			}
			Format struct{ Duration string }
		}
		if err := json.Unmarshal(raw, &info); err != nil {
			t.Fatal(err)
		}
		if len(info.Streams) != 1 || info.Streams[0].CodecType != "video" || info.Streams[0].Width != 1376 || info.Streams[0].Height != 768 {
			t.Fatalf("invalid decoded stream: %s", raw)
		}
		seconds, err := strconv.ParseFloat(info.Format.Duration, 64)
		if err != nil || seconds < 1.1 || seconds > 1.4 {
			t.Fatalf("invalid container timing: %s", raw)
		}
		if ext == ".gif" {
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			animation, err := gif.DecodeAll(file)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
			ticks := 0
			for _, delay := range animation.Delay {
				ticks += delay
			}
			if len(animation.Image) < 2 || ticks < 110 || ticks > 140 {
				t.Fatalf("GIF timing/frames: %d, %d", len(animation.Image), ticks)
			}
		}
		decode := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", path, "-f", "framemd5", "-")
		frames, err := decode.Output()
		if err != nil {
			t.Fatal(err)
		}
		hashes := map[string]bool{}
		for _, line := range bytes.Split(frames, []byte("\n")) {
			if len(line) == 0 || line[0] == '#' {
				continue
			}
			parts := strings.Split(string(line), ",")
			hashes[strings.TrimSpace(parts[len(parts)-1])] = true
		}
		if len(hashes) < 2 {
			t.Fatalf("renderer did not advance displayed text: %s", frames)
		}
		if os.Getenv("MIDDEN_CHECK_ARTIFACTS") != "" && ext == ".mp4" {
			for _, at := range []string{"0", "0.3"} {
				image := filepath.Join(root, "frame-"+at+".png")
				cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-n", "-ss", at, "-i", path, "-frames:v", "1", image)
				if raw, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("frame sample: %v: %s", err, raw)
				}
			}
		}
	}
}

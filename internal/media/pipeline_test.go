package media

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An independent subprocess double speaks the documented toolkit protocol.
// It copies a real encoded fixture; it is not real-toolkit acceptance.
func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "tools" {
		result := map[string]any{"ok": true, "execution": map[string]any{"network": false}, "warnings": []string{}}
		if os.Args[2] == "describe" {
			result["result"] = map[string]any{"network": false, "may_charge": false, "external_write": true, "request_schema": map[string]any{}, "result_schema": map[string]any{}}
		} else {
			var request struct {
				Audio  string `json:"audio_path"`
				Output string `json:"output_path"`
				Edit   struct {
					Runtime string `json:"render_runtime"`
					Cuts    []struct {
						ID, Source string
						In         float64 `json:"in_seconds"`
						Out        float64 `json:"out_seconds"`
					}
				} `json:"edit_decisions"`
			}
			raw, err := os.ReadFile(os.Args[len(os.Args)-1])
			if err != nil || json.Unmarshal(raw, &request) != nil || request.Edit.Runtime != "ffmpeg" || len(request.Edit.Cuts) != 1 {
				os.Exit(9)
			}
			if os.Getenv("UNRELATED_MODEL_TOKEN") != "" {
				os.Exit(8)
			}
			if request.Edit.Cuts[0].ID == "reject" {
				result["ok"] = false
				result["error"] = map[string]any{"code": "fixture_refusal", "message": "synthetic failure"}
			} else {
				in, err := os.Open(request.Edit.Cuts[0].Source)
				if err != nil {
					os.Exit(7)
				}
				out, err := os.OpenFile(request.Output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					os.Exit(6)
				}
				if _, err := io.Copy(out, in); err != nil {
					os.Exit(5)
				}
				out.Close()
				in.Close()
				result["result"] = map[string]any{"output": request.Output}
			}
		}
		json.NewEncoder(os.Stdout).Encode(result)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func encodedFixture(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is required for media rendering boundaries")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	commands := [][]string{
		{"-f", "lavfi", "-i", "color=c=blue:s=1920x1080:r=30:d=0.6", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.6", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-t", "0.6", filepath.Join(root, "slide.mp4")},
		{"-f", "lavfi", "-i", "sine=frequency=440:duration=0.6", "-c:a", "pcm_s16le", filepath.Join(root, "narration.wav")},
	}
	for _, args := range commands {
		args = append([]string{"-v", "error", "-nostdin", "-y"}, args...)
		if raw, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("encode fixture: %v: %s", err, raw)
		}
	}
}

func TestMediaPipelineContractWithEncodedAssetsAndIsolatedEnvironment(t *testing.T) {
	root, m := mediaFixture(t)
	encodedFixture(t, root)
	plan, err := Load(writeManifest(t, root, m))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(root, "slide.mp4"))
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("UNRELATED_MODEL_TOKEN", "synthetic-do-not-inherit")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := filepath.Join(root, "new.mp4")
	if _, err := Render(ctx, plan, executable, out); err != nil {
		t.Fatal(err)
	}
	info, err := probe(ctx, out)
	if err != nil || info.Video != 1 || info.Audio != 1 {
		t.Fatalf("result not playable: %+v, %v", info, err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "slide.mp4"))
	if string(before) != string(after) {
		t.Fatal("source clip changed")
	}
	if _, err := Render(ctx, plan, executable, out); err == nil {
		t.Fatal("existing output accepted")
	}
}

func TestMediaPipelineFailureNeverBecomesAFalseVideo(t *testing.T) {
	root, m := mediaFixture(t)
	encodedFixture(t, root)
	m.Slides[0].ID = "reject"
	plan, err := Load(writeManifest(t, root, m))
	if err != nil {
		t.Fatal(err)
	}
	executable, _ := os.Executable()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := filepath.Join(root, "failed.mp4")
	if _, err := Render(ctx, plan, executable, out); err == nil || !strings.Contains(err.Error(), "fixture_refusal") {
		t.Fatalf("false success: %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("left false deliverable")
	}
	plan.Duration = 2
	if _, err := Render(ctx, plan, executable, out); err == nil || !strings.Contains(err.Error(), "narration") {
		t.Fatalf("silent narration truncation: %v", err)
	}
}

func TestMediaRealToolkitIntegration(t *testing.T) {
	executable := os.Getenv("MIDDEN_TEST_VIDEO_TOOLKIT")
	if executable == "" {
		t.Skip("explicit MIDDEN_TEST_VIDEO_TOOLKIT required for real-toolkit acceptance")
	}
	root, m := mediaFixture(t)
	encodedFixture(t, root)
	plan, err := Load(writeManifest(t, root, m))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "narrated-fixture.mp4")
	if artifacts := os.Getenv("MIDDEN_CHECK_ARTIFACTS"); artifacts != "" {
		out = filepath.Join(artifacts, "video", "narrated-fixture.mp4")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := Render(ctx, plan, executable, out); err != nil {
		t.Fatal(err)
	}
	info, err := probe(ctx, out)
	if err != nil || info.Audio == 0 || info.Video != 1 {
		t.Fatalf("real video: %+v, %v", info, err)
	}
	t.Log("Real local-toolkit fixture (tone, not speech):", out)
}

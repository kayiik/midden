package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/command"
	"github.com/kayiik/midden/internal/redact"
)

type envelope struct {
	OK        bool                           `json:"ok"`
	Result    json.RawMessage                `json:"result"`
	Error     struct{ Code, Message string } `json:"error"`
	Warnings  []string                       `json:"warnings"`
	Execution struct {
		Network       *bool    `json:"network"`
		EstimatedCost *float64 `json:"estimated_cost"`
		ActualCost    *float64 `json:"actual_cost"`
	} `json:"execution"`
}

func Render(ctx context.Context, p Plan, executable, out string) ([]string, error) {
	if strings.ToLower(filepath.Ext(out)) != ".mp4" {
		return nil, fmt.Errorf("narrated-video output must end in .mp4")
	}
	if executable == "" {
		return nil, fmt.Errorf("select a local video toolkit with --pipeline EXECUTABLE; see the media integration contract")
	}
	if _, err := os.Lstat(out); err == nil {
		return nil, fmt.Errorf("video output already exists")
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	executable, err := exec.LookPath(executable)
	if err != nil {
		return nil, fmt.Errorf("configured video toolkit is unavailable")
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "midden-video-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	description, err := invoke(ctx, work, executable, "tools", "describe", "video_compose")
	if err != nil {
		return nil, err
	}
	var declaration struct {
		Network   *bool           `json:"network"`
		MayCharge *bool           `json:"may_charge"`
		Writes    *bool           `json:"external_write"`
		Request   json.RawMessage `json:"request_schema"`
		Result    json.RawMessage `json:"result_schema"`
	}
	if json.Unmarshal(description.Result, &declaration) != nil || declaration.Network == nil || *declaration.Network || declaration.MayCharge == nil || *declaration.MayCharge || declaration.Writes == nil || !*declaration.Writes || len(declaration.Request) == 0 || len(declaration.Result) == 0 {
		return nil, fmt.Errorf("video toolkit must explicitly declare a local, non-chargeable video_compose contract")
	}
	stage := filepath.Join(work, "assets")
	if err := os.MkdirAll(stage, 0700); err != nil {
		return nil, err
	}
	staged := p
	total := int64(0)
	names := append([]string{p.Manifest.Audio}, videoNames(p.Manifest.Slides)...)
	for i, name := range names {
		file, err := p.openAsset(name)
		if err != nil {
			return nil, err
		}
		stat, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}
		total += stat.Size()
		if total > 512<<20 {
			file.Close()
			return nil, fmt.Errorf("video staging exceeds 512 MiB")
		}
		local := fmt.Sprintf("input-%02d%s", i, strings.ToLower(filepath.Ext(name)))
		if err := copyExclusive(file, filepath.Join(stage, local), stat.Size()); err != nil {
			file.Close()
			return nil, err
		}
		file.Close()
		if i == 0 {
			staged.Manifest.Audio = local
		} else {
			staged.Manifest.Slides = append([]Slide{}, staged.Manifest.Slides...)
			staged.Manifest.Slides[i-1].Video = local
		}
	}
	for _, slide := range staged.Manifest.Slides {
		info, err := probe(ctx, filepath.Join(stage, slide.Video))
		if err != nil {
			return nil, err
		}
		if info.Video == 0 || info.Duration+0.05 < slide.Out {
			return nil, fmt.Errorf("a slide's recorded clip is shorter than its selected range or lacks video")
		}
	}
	audio, err := probe(ctx, filepath.Join(stage, staged.Manifest.Audio))
	if err != nil {
		return nil, err
	}
	if audio.Audio == 0 || audio.Duration < p.Duration-0.1 || audio.Duration > p.Duration+0.1 {
		return nil, fmt.Errorf("narration must cover the selected timeline within 100 ms; regenerate timing/assets before rendering")
	}
	output := filepath.Join(work, "output.mp4")
	request, err := json.Marshal(staged.Request(stage, output))
	if err != nil {
		return nil, err
	}
	requestPath := filepath.Join(work, "request.json")
	if err := os.WriteFile(requestPath, request, 0600); err != nil {
		return nil, err
	}
	result, err := invoke(ctx, work, executable, "tools", "run", "video_compose", "--input", requestPath)
	if err != nil {
		return nil, err
	}
	if result.Execution.Network == nil || *result.Execution.Network || result.Execution.ActualCost != nil && *result.Execution.ActualCost != 0 || result.Execution.EstimatedCost != nil && *result.Execution.EstimatedCost != 0 {
		return nil, fmt.Errorf("video toolkit did not retain its declared local/no-charge execution boundary")
	}
	info, err := probe(ctx, output)
	if err != nil {
		return nil, err
	}
	if info.Video != 1 || info.Audio < 1 || info.Width != 1920 || info.Height != 1080 || info.FPS != "30/1" || info.VideoCodec != "h264" || info.AudioCodec != "aac" || info.Duration < p.Duration-0.1 || info.Duration > p.Duration+0.1 {
		return nil, fmt.Errorf("video output does not match the 1920x1080/30fps H.264/AAC narrated timeline")
	}
	file, err := os.Open(output)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 256<<20 {
		return nil, fmt.Errorf("video output must be a regular file of at most 256 MiB")
	}
	if err := copyExclusive(file, out, stat.Size()); err != nil {
		return nil, err
	}
	for i := range result.Warnings {
		result.Warnings[i] = redact.Text(result.Warnings[i]).Text
	}
	return result.Warnings, nil
}

func invoke(ctx context.Context, work, executable string, args ...string) (envelope, error) {
	var result envelope
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir, cmd.Env = work, localEnv(work)
	stdout, stderr := &boundedLog{limit: 512 << 10}, &boundedLog{limit: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := command.Run(ctx, cmd); err != nil {
		return result, fmt.Errorf("local video toolkit failed: %w: %s", err, redact.Text(stderr.String()).Text)
	}
	if stdout.overflow || json.Unmarshal(stdout.Bytes(), &result) != nil {
		return result, fmt.Errorf("video toolkit did not return one bounded JSON envelope")
	}
	if !result.OK {
		return result, fmt.Errorf("video toolkit: %s: %s", redact.Text(result.Error.Code).Text, redact.Text(result.Error.Message).Text)
	}
	return result, nil
}

func localEnv(work string) []string {
	allowed := map[string]bool{"PATH": true, "PATHEXT": true, "SYSTEMROOT": true, "WINDIR": true, "TMP": true, "TEMP": true, "LANG": true, "LC_ALL": true, "COMSPEC": true}
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if allowed[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	return append(env, "HOME="+work, "USERPROFILE="+work, "XDG_CONFIG_HOME="+work, "XDG_DATA_HOME="+work, "NO_COLOR=1")
}

func copyExclusive(in io.Reader, path string, size int64) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		file.Close()
		if err != nil {
			os.Remove(path)
		}
	}()
	n, err := io.Copy(file, io.LimitReader(in, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("media input changed while being copied")
	}
	err = file.Close()
	return err
}

type boundedLog struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *boundedLog) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len()+n > b.limit {
		b.overflow = true
	}
	b.Buffer.Write(p[:min(n, max(0, b.limit-b.Len()))])
	return n, nil
}

type streamInfo struct {
	Video, Audio, Width, Height int
	FPS, VideoCodec, AudioCodec string
	Duration                    float64
}

func probe(ctx context.Context, path string) (streamInfo, error) {
	var result streamInfo
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", path)
	stdout, stderr := &boundedLog{limit: 64 << 10}, &boundedLog{limit: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := command.Run(ctx, cmd); err != nil {
		return result, fmt.Errorf("local ffprobe could not inspect media: %w", err)
	}
	var info struct {
		Streams []struct {
			Type          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			Width, Height int
			FPS           string `json:"r_frame_rate"`
		}
		Format struct{ Duration string }
	}
	if stdout.overflow || json.Unmarshal(stdout.Bytes(), &info) != nil {
		return result, fmt.Errorf("ffprobe returned invalid bounded metadata")
	}
	var err error
	result.Duration, err = strconv.ParseFloat(info.Format.Duration, 64)
	if err != nil || math.IsNaN(result.Duration) || math.IsInf(result.Duration, 0) || result.Duration <= 0 {
		return result, fmt.Errorf("media has no positive finite recorded duration")
	}
	for _, s := range info.Streams {
		switch s.Type {
		case "video":
			result.Video++
			result.Width, result.Height, result.FPS, result.VideoCodec = s.Width, s.Height, s.FPS, s.Codec
		case "audio":
			result.Audio++
			result.AudioCodec = s.Codec
		}
	}
	return result, nil
}

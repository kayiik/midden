package replay

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/redact"
)

// Render uses a single local FFmpeg process. Only generated filenames enter
// filter syntax; recorded text is read from textfiles with expansion disabled.
// Static timed filters also work where textfile is not a runtime option.
// Callers enforce source-store destination protection.
func Render(ctx context.Context, screens []Screen, out, font string) error {
	ext := strings.ToLower(filepath.Ext(out))
	if ext != ".gif" && ext != ".mp4" {
		return fmt.Errorf("render output must end in .gif or .mp4")
	}
	if len(screens) == 0 || len(screens) > 200 || Duration(screens) > 600 {
		return fmt.Errorf("GIF/MP4 rendering requires 1..200 screens and at most 10 minutes; narrow the selection or export .cast")
	}
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("output already exists")
	} else if !os.IsNotExist(err) {
		return err
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("local replay rendering requires FFmpeg on PATH (asciinema export does not)")
	}
	fontData, err := readFont(font)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "midden-replay-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err := os.WriteFile(filepath.Join(work, "font.ttf"), fontData, 0600); err != nil {
		return err
	}
	filters := []string{}
	for i, screen := range screens {
		name := fmt.Sprintf("screen-%04d.txt", i)
		if err := os.WriteFile(filepath.Join(work, name), []byte(screen.Text), 0600); err != nil {
			return err
		}
		end := Duration(screens)
		if i+1 < len(screens) {
			end = screens[i+1].At
		}
		filters = append(filters, fmt.Sprintf("drawtext=fontfile=font.ttf:textfile=%s:expansion=none:fontcolor=0xe6edf3:fontsize=20:line_spacing=4:x=24:y=24:enable='gte(t,%.6f)*lt(t,%.6f)'", name, screen.At, end))
	}
	filter := "[0:v]" + strings.Join(filters, ",")
	duration := strconv.FormatFloat(Duration(screens), 'f', 6, 64)
	// Palette generation waits for EOF. Bound the source itself, rather than
	// only output -t, which leaves an infinite colour input behind the filter.
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-f", "lavfi", "-i", "color=c=0x0f161d:s=1376x768:r=20:d=" + duration, "-t", duration}
	if ext == ".gif" {
		filter += ",split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer[out]"
		args = append(args, "-filter_complex_script", "filters.txt", "-map", "[out]", "-loop", "0")
	} else {
		filter += "[out]"
		args = append(args, "-filter_complex_script", "filters.txt", "-map", "[out]", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-movflags", "+faststart")
	}
	if err := os.WriteFile(filepath.Join(work, "filters.txt"), []byte(filter), 0600); err != nil {
		return err
	}
	args = append(args, "render"+ext)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Dir, cmd.WaitDelay = work, 2*time.Second
	log := &renderLog{}
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("local replay rendering: %w", ctx.Err())
		}
		return fmt.Errorf("FFmpeg replay rendering failed: %w: %s", err, redact.Text(log.String()).Text)
	}
	// Some filter command failures are logged without a nonzero process exit.
	if strings.TrimSpace(log.String()) != "" {
		return fmt.Errorf("FFmpeg reported a rendering error: %s", redact.Text(log.String()).Text)
	}
	return copyNew(filepath.Join(work, "render"+ext), out)
}

func readFont(path string) ([]byte, error) {
	if path == "" {
		for _, candidate := range []string{
			filepath.Join(os.Getenv("WINDIR"), "Fonts", "consola.ttf"),
			"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
			"/usr/share/fonts/dejavu-sans-mono-fonts/DejaVuSansMono.ttf",
			"/System/Library/Fonts/Menlo.ttc",
		} {
			if !filepath.IsAbs(candidate) {
				continue
			}
			if stat, err := os.Stat(candidate); err == nil && stat.Mode().IsRegular() {
				path = candidate
				break
			}
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("replay rendering requires a local monospace font; pass --font PATH.ttf")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 16<<20 {
		return nil, fmt.Errorf("font must be a regular file of at most 16 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, (16<<20)+1))
	if err != nil || len(data) > 16<<20 {
		return nil, fmt.Errorf("cannot read bounded local font")
	}
	return data, nil
}

func copyNew(source, destination string) (err error) {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	stat, err := in.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 || stat.Size() > 256<<20 {
		return fmt.Errorf("rendered file must be nonempty and at most 256 MiB")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		out.Close()
		if err != nil {
			os.Remove(destination)
		}
	}()
	if _, err = io.Copy(out, io.LimitReader(in, (256<<20)+1)); err != nil {
		return err
	}
	err = out.Close()
	return err
}

type renderLog struct{ bytes.Buffer }

func (b *renderLog) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len() < 4096 {
		b.Buffer.Write(p[:min(n, 4096-b.Len())])
	}
	return n, nil
}

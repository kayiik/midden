// Package style selects editable writing guidance without calling a model.
package style

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/redact"
)

const Filename = "midden-style.md"

const Default = `# My Midden writing style

Edit this file to describe how your work should sound. A request's explicit
audience, purpose and format take precedence over these defaults.

## Voice
- Plain, direct language with concrete examples.
- Start with the useful point. Keep headings and sentences informative.
- Explain specialist terms when the reader needs them.
- Preserve uncertainty, counterevidence and the limits of the records.

## Audience
- Default: a developer who knows the basics and needs the practical lesson.
- Adapt the detail for individuals, clients or teams when requested.

## Prefer
- Specific observations, commands and outcomes over broad claims.
- A short example that teaches the pattern.
- Citations near the claims they support.

## Avoid
- Hype, filler, invented success and unexplained jargon.
- Secrets, private identifiers and unnecessary personal details.

## Samples and team guidance
List the writing samples or team guide you want the agent to use here.
The agent may propose changes from those samples; keep your edits intact.
`

type Selection struct {
	Origin string `json:"origin"`
	Path   string `json:"path,omitempty"`
	Text   string `json:"text"`
}

// Load chooses explicit file, current work area's file, user guidance, then
// the useful built-in default. It never writes or edits a style file.
func Load(cwd, state, explicit string) (Selection, error) {
	if explicit != "" {
		return read(explicit, "explicit")
	}
	for _, candidate := range []struct{ path, origin string }{{filepath.Join(cwd, Filename), "project"}, {filepath.Join(state, "style.md"), "user"}} {
		_, err := os.Stat(candidate.path)
		if err == nil {
			return read(candidate.path, candidate.origin)
		}
		if !os.IsNotExist(err) {
			return Selection{}, err
		}
	}
	return Selection{Origin: "default", Text: Default}, nil
}

func read(path, origin string) (Selection, error) {
	file, err := os.Open(path)
	if err != nil {
		return Selection{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return Selection{}, fmt.Errorf("style must be a regular text file of at most 64 KiB")
	}
	raw := make([]byte, info.Size())
	if _, err := file.ReadAt(raw, 0); err != nil && len(raw) > 0 {
		return Selection{}, err
	}
	return Selection{Origin: origin, Path: path, Text: redact.Text(string(raw)).Text}, nil
}

func Init(path string, roots adapter.Roots) error {
	if err := adapter.CheckDestination(path, roots); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(Default)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

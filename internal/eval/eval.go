// Package eval runs deterministic extractor and plugin fixtures.
package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kayiik/midden/internal/plugin"
)

const FixtureSchema = "midden.eval/v1"

type Fixture struct {
	Schema     string                      `json:"schema"`
	Name       string                      `json:"name"`
	Seed       string                      `json:"seed,omitempty"`
	Candidates []plugin.ExtractorCandidate `json:"candidates"`
	Want       []string                    `json:"want,omitempty"`
	Reject     []string                    `json:"reject,omitempty"`
}

type Failure struct {
	Fixture string `json:"fixture"`
	Reason  string `json:"reason"`
}

type Report struct {
	Schema   string    `json:"schema"`
	Tests    int       `json:"tests"`
	Passed   int       `json:"passed"`
	Failed   int       `json:"failed"`
	Valid    bool      `json:"valid"`
	Failures []Failure `json:"failures"`
}

func Add(dir, name string, raw []byte) (string, error) {
	var fixture Fixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		return "", fmt.Errorf("invalid eval fixture: %w", err)
	}
	if err := validateFixture(fixture); err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(fixture.Name)
	}
	if name == "" {
		return "", fmt.Errorf("eval fixture name is required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create eval directory: %w", err)
	}
	path := filepath.Join(dir, name+".json")
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("eval fixture already exists: %s", path)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	normalized, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		return "", err
	}
	raw = normalized
	raw = append(raw, '\n')
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err = file.Write(raw); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err = file.Close(); err != nil {
		return "", err
	}
	return path, nil
}

func Run(dir string) (Report, error) {
	report := Report{Schema: FixtureSchema, Failures: []Failure{}, Valid: false}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return report, fmt.Errorf("read eval directory: %w", err)
	}
	paths := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		report.Failed = 1
		report.Failures = append(report.Failures, Failure{Fixture: "(none)", Reason: "eval suite contains zero tests"})
		return report, fmt.Errorf("eval suite contains zero tests")
	}
	report.Tests = len(paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			report.Failed++
			report.Failures = append(report.Failures, Failure{Fixture: filepath.Base(path), Reason: err.Error()})
			continue
		}
		var fixture Fixture
		if err = json.Unmarshal(raw, &fixture); err != nil {
			report.Failed++
			report.Failures = append(report.Failures, Failure{Fixture: filepath.Base(path), Reason: "invalid JSON: " + err.Error()})
			continue
		}
		name := fixture.Name
		if name == "" {
			name = filepath.Base(path)
		}
		if err = validateFixture(fixture); err != nil {
			report.Failed++
			report.Failures = append(report.Failures, Failure{Fixture: name, Reason: err.Error()})
			continue
		}
		failed := false
		for _, candidate := range fixture.Candidates {
			text := strings.ToLower(candidate.Text)
			for _, want := range fixture.Want {
				want = strings.TrimSpace(want)
				if want == "" {
					continue
				}
				if !strings.Contains(text, strings.ToLower(want)) {
					report.Failed++
					report.Failures = append(report.Failures, Failure{
						Fixture: name,
						Reason:  "missing wanted text: " + want,
					})
					failed = true
					break
				}
			}
			for _, reject := range fixture.Reject {
				reject = strings.TrimSpace(reject)
				if reject == "" {
					continue
				}
				if strings.Contains(text, strings.ToLower(reject)) {
					report.Failed++
					report.Failures = append(report.Failures, Failure{
						Fixture: name,
						Reason:  "seeded regression matched rejected text: " + reject,
					})
					failed = true
					break
				}
			}
		}
		if !failed {
			report.Passed++
		}
	}
	report.Valid = report.Failed == 0
	if !report.Valid {
		return report, fmt.Errorf("eval suite has %d failure(s)", report.Failed)
	}
	return report, nil
}

func validateFixture(fixture Fixture) error {
	if fixture.Schema != FixtureSchema {
		return fmt.Errorf("eval fixture schema must be %s", FixtureSchema)
	}
	if strings.TrimSpace(fixture.Name) == "" {
		return fmt.Errorf("eval fixture name is required")
	}
	if len(fixture.Candidates) == 0 {
		return fmt.Errorf("eval fixture must contain at least one candidate")
	}
	for _, candidate := range fixture.Candidates {
		if err := plugin.ValidateExtractorCandidate(candidate); err != nil {
			return err
		}
	}
	return nil
}

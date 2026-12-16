package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	coreStdoutLimit = 64 << 10
	coreStderrLimit = 8 << 10
	coreMaxArgs     = 100
	coreMaxArgBytes = 32768
)

// coreSlots bounds the Core processes the App runs at once.
var coreSlots = make(chan struct{}, 8)

type cachedSourceEnvironment struct {
	Strict      bool              `json:"strict"`
	Environment map[string]string `json:"environment"`
}

type coreHarnessSnapshot struct {
	Profiles          map[string]cachedHarnessProfile
	HarnessDir        string
	StateDir          string
	SourceEnvironment cachedSourceEnvironment
}

// coreOutput is one finished core call. ExitCode is -1 when the process did
// not start or did not exit normally.
type coreOutput struct {
	Stdout        string
	Stderr        string
	ExitCode      int
	StdoutClipped bool
	StderrClipped bool
}

// runCore runs the core in the person's files, with the person's own Core
// state. The error is the process error, if any.
func (a *App) runCore(ctx context.Context, args []string) (coreOutput, error) {
	result := coreOutput{ExitCode: -1}
	select {
	case coreSlots <- struct{}{}:
		defer func() { <-coreSlots }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	cmd := exec.CommandContext(ctx, a.opts.Core, args...)
	cmd.Dir = a.paths.Files
	cmd.Env = a.coreEnv()
	cmd.WaitDelay = 5 * time.Second
	stdout := boundedOutput{max: coreStdoutLimit}
	stderr := boundedOutput{max: coreStderrLimit}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	result.Stdout, result.Stderr = stdout.String(), stderr.String()
	result.StdoutClipped, result.StderrClipped = stdout.clipped, stderr.clipped
	return result, err
}

// loadHarnesses caches the Core's active profile names once for the App status.
func (a *App) loadHarnesses() {
	a.harnesses = map[string]string{}
	a.harnessProfiles = map[string]cachedHarnessProfile{}
	if a.opts.harnessSnapshot == nil {
		return
	}
	a.harnessProfiles = a.opts.harnessSnapshot.Profiles
	for _, profile := range a.harnessProfiles {
		tool := profile.Tool
		name := strings.TrimSpace(profile.DisplayName)
		if name == "" {
			name = tool
		}
		a.harnesses[tool] = name
	}
}

func (a *App) coreEnv() []string {
	return appCoreEnvironment(a.opts)
}

var fixedSourceEnvironmentNames = map[string]bool{
	"MIDDEN_CLAUDE_ROOT":  true,
	"MIDDEN_COPILOT_ROOT": true,
	"MIDDEN_CODEX_ROOT":   true,
	"MIDDEN_OPENCODE_DB":  true,
}

const sourcesOnlyEnvironmentName = "MIDDEN_SOURCES_ONLY"

func appHasExplicitSourceScope(opts Options) bool {
	_, restricted := os.LookupEnv(sourcesOnlyEnvironmentName)
	_, configured := opts.CoreEnv[sourcesOnlyEnvironmentName]
	return restricted || configured || len(opts.SourceEnv) > 0 || os.Getenv("MIDDEN_HARNESS_DIR") != "" || opts.CoreEnv["MIDDEN_HARNESS_DIR"] != ""
}

func (s coreHarnessSnapshot) bindings() map[string]string {
	bindings := map[string]string{"MIDDEN_HARNESS_DIR": s.HarnessDir}
	for key, value := range s.SourceEnvironment.Environment {
		bindings[key] = value
	}
	if s.StateDir != "" {
		bindings["MIDDEN_HOME"] = s.StateDir
	}
	if s.SourceEnvironment.Strict {
		bindings[sourcesOnlyEnvironmentName] = "1"
	}
	return bindings
}

func appCoreEnvironment(opts Options) []string {
	overrides := map[string]string{}
	for _, values := range []map[string]string{opts.SourceEnv, opts.CoreEnv} {
		for key, value := range values {
			overrides[strings.ToUpper(key)] = value
		}
	}
	// An explicit strict options map is a closed selection. On an ordinary
	// launch, both built-in and declared custom roots come from the shell.
	_, closed := overrides[sourcesOnlyEnvironmentName]
	if opts.harnessSnapshot != nil {
		closed = true
		for key, value := range opts.harnessSnapshot.bindings() {
			overrides[key] = value
		}
	} else if !closed && len(opts.SourceEnv) > 0 {
		if _, ambient := os.LookupEnv(sourcesOnlyEnvironmentName); !ambient {
			overrides[sourcesOnlyEnvironmentName] = "1"
		}
	}
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		key := strings.ToUpper(name)
		if _, replaced := overrides[key]; replaced {
			continue
		}
		if closed && strings.HasPrefix(key, "MIDDEN_") && key != "MIDDEN_HOME" && key != "MIDDEN_HARNESS_DIR" {
			continue
		}
		env = append(env, entry)
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

func parseHarnessSnapshot(raw []byte) (coreHarnessSnapshot, bool) {
	var report struct {
		Schema            string                   `json:"schema"`
		HarnessDir        string                   `json:"harness_dir"`
		StateDir          string                   `json:"state_dir"`
		SourceEnvironment *cachedSourceEnvironment `json:"source_environment"`
		Profiles          []cachedHarnessProfile   `json:"profiles"`
	}
	if json.Unmarshal(raw, &report) != nil || report.Schema != "midden.harness-profile/v1" {
		return coreHarnessSnapshot{}, false
	}
	if report.SourceEnvironment == nil ||
		report.SourceEnvironment.Environment == nil {
		return coreHarnessSnapshot{}, false
	}
	snapshot := coreHarnessSnapshot{
		Profiles:          map[string]cachedHarnessProfile{},
		HarnessDir:        strings.TrimSpace(report.HarnessDir),
		StateDir:          report.StateDir,
		SourceEnvironment: *report.SourceEnvironment,
	}
	for _, profile := range report.Profiles {
		tool := strings.TrimSpace(profile.Tool)
		if tool == "" ||
			profile.Schema != "midden.harness-profile/v1" ||
			(!coreSourceTools[tool] && strings.TrimSpace(profile.Driver) != "jsonl-tree") {
			continue
		}
		profile.Tool = tool
		snapshot.Profiles[tool] = profile
	}
	return snapshot, true
}

func readCoreHarnessSnapshot(opts Options) (coreHarnessSnapshot, bool) {
	if strings.TrimSpace(opts.Core) == "" {
		return coreHarnessSnapshot{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, opts.Core, "harnesses", "--json")
	cmd.Env = appCoreEnvironment(opts)
	out := boundedOutput{max: coreStdoutLimit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.clipped {
		return coreHarnessSnapshot{}, false
	}
	return parseHarnessSnapshot([]byte(out.String()))
}

var (
	coreCommands = map[string]bool{"ls": true, "list": true, "find": true, "show": true, "read": true, "search": true, "collect": true,
		"collection": true, "assets": true, "brief": true, "assay": true, "usage": true, "resume": true, "help": true, "--help": true, "version": true,
		"style": true, "share-safe": true, "receipt": true, "replay": true, "video": true,
		"context": true, "skill": true, "flow": true, "corpus": true, "harnesses": true}
	coreOperations = map[string]bool{"inspect": true, "read": true, "search": true, "select": true, "merge": true, "verify": true, "export": true}
	coreSwitches   = map[string]bool{"--json": true, "--all": true, "--live": true, "--assets": true, "--include-tools": true, "--help": true,
		"--h": true, "--group": true, "--sizes": true, "--handoff": true, "--exact": true, "--summary": true, "--omit-workspace": true}
	coreValueFlags = map[string]bool{"--tool": true, "--session": true, "--query": true, "--record": true, "--view": true, "--limit": true,
		"--offset": true, "--chars": true, "--before": true, "--after": true, "--format": true, "--out": true, "--days": true,
		"--workspace": true, "--repo": true, "--top": true, "--turns": true, "--clip": true, "--scan": true, "--quote": true,
		"--collection": true, "--sources": true, "--video-out": true,
		"--budget": true, "--privacy": true, "--name": true, "--skills": true, "--seed": true}
	coreAppFlags = map[string]bool{"--state": true, "--copilot-root": true, "--claude-root": true, "--opencode-db": true, "--codex-root": true, "--sources-only": true}
)

// coreCall is a parsed core argument list.
type coreCall struct {
	command    string
	operation  string              // collection operation
	positional []string            // after the command and operation
	flags      map[string][]string // canonical --name to values; switches record their attached value
}

func (c coreCall) has(name string) bool {
	_, ok := c.flags[name]
	return ok
}

// parseCoreArgs reads arguments as the core's flag parsing does: a value flag
// consumes the next token, which is then never read as a flag.
func parseCoreArgs(args []string) (coreCall, error) {
	if len(args) == 0 || len(args) > coreMaxArgs {
		return coreCall{}, fmt.Errorf("provide 1..100 CLI arguments")
	}
	total := 0
	for _, arg := range args {
		total += len(arg)
	}
	if total > coreMaxArgBytes {
		return coreCall{}, fmt.Errorf("arguments exceed size limit")
	}
	call := coreCall{command: args[0], flags: map[string][]string{}}
	if !coreCommands[call.command] {
		return coreCall{}, fmt.Errorf("this command is not available in the App")
	}
	rest := args[1:]
	if call.command == "collection" {
		if len(rest) == 0 {
			return coreCall{}, fmt.Errorf("collection requires an operation: inspect, read, search, select, merge, verify or export")
		}
		call.operation, rest = rest[0], rest[1:]
		if !coreOperations[call.operation] && call.operation != "--help" && call.operation != "-h" {
			return coreCall{}, fmt.Errorf("collection operation must be inspect, read, search, select, merge, verify or export")
		}
	}
	operations := map[string]map[string]bool{
		"style":   {"show": true, "init": true},
		"receipt": {"verify": true},
		"usage":   {"summary": true, "activity": true, "outcome": true},
		"video":   {"plan": true},
		"context": {"pack": true},
		"skill":   {"bundle": true},
		"flow":    {"bundle": true},
		"corpus":  {"export": true},
	}
	if allowed := operations[call.command]; len(rest) > 0 && allowed[rest[0]] {
		call.operation, rest = rest[0], rest[1:]
	}
	switch call.command {
	case "video":
		if call.operation != "plan" {
			return coreCall{}, fmt.Errorf("the App's structured Core interface supports video planning; rendering uses the configured media workflow")
		}
	case "context":
		if call.operation != "pack" {
			return coreCall{}, fmt.Errorf("context requires operation: pack")
		}
	case "skill":
		if call.operation != "bundle" {
			return coreCall{}, fmt.Errorf("skill requires operation: bundle")
		}
	case "flow":
		if call.operation != "bundle" {
			return coreCall{}, fmt.Errorf("flow requires operation: bundle")
		}
	case "corpus":
		if call.operation != "export" {
			return coreCall{}, fmt.Errorf("corpus requires operation: export")
		}
	}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if !strings.HasPrefix(arg, "-") {
			call.positional = append(call.positional, arg)
			continue
		}
		if arg == "--" {
			return coreCall{}, fmt.Errorf("argument separator is not supported by the restricted core tool")
		}
		name, value, attached := strings.Cut(arg, "=")
		name = "--" + strings.TrimLeft(name, "-")
		switch {
		case coreAppFlags[name]:
			return coreCall{}, fmt.Errorf("the App sets where session records and Core's state are")
		case coreSwitches[name] && !(attached && name == "--h"):
		case coreValueFlags[name]:
			if !attached {
				if i+1 >= len(rest) {
					return coreCall{}, fmt.Errorf("flag %s requires a value", arg)
				}
				i++
				value = rest[i]
			}
		default:
			return coreCall{}, fmt.Errorf("unsupported core flag %s; inspect the command help", name)
		}
		call.flags[name] = append(call.flags[name], value)
	}
	return call, nil
}

// validateCoreArgs is the App's validator for Core calls: allowlisted commands
// and flags, settings the App owns, collection paths confined to the person's
// files and new output destinations among them.
func (a *App) validateCoreArgs(args []string) error {
	call, err := parseCoreArgs(args)
	if err != nil {
		return err
	}
	for _, out := range call.flags["--out"] {
		if err := a.newDestination(out); err != nil {
			return err
		}
	}
	for _, out := range call.flags["--video-out"] {
		if err := a.newDestination(out); err != nil {
			return err
		}
	}
	for _, flag := range []string{"--sources", "--collection"} {
		for _, path := range call.flags[flag] {
			if err := a.writePath(path); err != nil {
				return err
			}
		}
	}
	if call.command == "replay" {
		for _, out := range call.flags["--out"] {
			if err := a.newDestination(out + ".replay.json"); err != nil {
				return err
			}
		}
	}
	if call.command == "video" {
		for _, out := range call.flags["--out"] {
			if err := a.newDestination(out + ".video.json"); err != nil {
				return err
			}
		}
	}
	if call.command == "collection" || call.command == "receipt" || call.command == "share-safe" || call.command == "video" || call.command == "flow" {
		for _, path := range call.positional {
			if err := a.writePath(path); err != nil {
				return err
			}
		}
	}
	for _, skillsDir := range call.flags["--skills"] {
		if a.opts.Skills == "" || filepath.Clean(skillsDir) != filepath.Clean(a.opts.Skills) {
			return fmt.Errorf("skills directory must match the installed App skills folder")
		}
	}
	if call.command == "style" && call.operation == "init" && !call.has("--out") {
		return fmt.Errorf("style init requires an explicit new workspace destination")
	}
	return nil
}

// newDestination accepts only a path among the person's files that does not
// exist yet.
func (a *App) newDestination(name string) error {
	if err := a.writePath(name); err != nil {
		return err
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.paths.Files, path)
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("output destination already exists; choose a new path")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("output destination cannot be created")
	}
	return nil
}

type boundedOutput struct {
	bytes.Buffer
	max     int
	clipped bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.max - b.Len()
	if remaining < n {
		b.clipped = true
		p = p[:max(remaining, 0)]
	}
	_, err := b.Buffer.Write(p)
	return n, err
}

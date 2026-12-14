// Package harness loads declarative harness profiles (midden.harness-profile/v1)
// so storage paths, JSON field selectors, turn filters, usage accounting,
// asset containers, version ranges, and assay record classifications live in
// configuration rather than per-harness Go code.
//
// Embedded defaults ship inside the binary and can be overridden or extended
// at runtime via MIDDEN_HARNESS_DIR (or explicit LoadDir calls) without
// recompiling Midden.
package harness

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
)

const Schema = "midden.harness-profile/v1"

const (
	DriverJSONLTree   = "jsonl-tree"
	DriverSQLiteStore = "sqlite-store"
)

var (
	safeDiscoveryEnvName       = regexp.MustCompile(`^MIDDEN_[A-Z0-9_]+$`)
	sourceDiscoveryEnvName     = regexp.MustCompile(`^MIDDEN(_[A-Z0-9]+)*_(ROOT|DIR|DB|FILE|PATH)$`)
	credentialDiscoveryEnvName = regexp.MustCompile(`(?i)(^|_)(API_?KEY|KEYS?|TOKENS?|SECRETS?|PASSWORDS?|CREDENTIALS?|AUTH|COOKIE|BEARER)($|_)`)
)

//go:embed profiles/*.json
var builtinProfilesFS embed.FS

// Profile declares how Midden discovers and reads one AI CLI harness.
type Profile struct {
	Schema         string            `json:"schema"`
	Tool           string            `json:"tool"`
	DisplayName    string            `json:"display_name,omitempty"`
	Driver         string            `json:"driver"`
	TestedVersions [2]string         `json:"tested_versions,omitempty"`
	Discovery      DiscoveryConfig   `json:"discovery"`
	Resume         ResumeConfig      `json:"resume,omitempty"`
	Records        RecordsConfig     `json:"records,omitempty"`
	Usage          UsageConfig       `json:"usage,omitempty"`
	Assets         AssetsConfig      `json:"assets,omitempty"`
	AssayKinds     map[string]string `json:"assay_kinds,omitempty"`

	// Source records where the active profile came from ("builtin" or file path).
	Source string `json:"source,omitempty"`

	// Compiled regexes populated by Compile/Validate.
	filenameIDRe    *regexp.Regexp
	sessionIDRe     *regexp.Regexp
	injectedUserRes []*regexp.Regexp
}

type DiscoveryConfig struct {
	DefaultRoot           string   `json:"default_root"`
	EnvVar                string   `json:"env_var,omitempty"`
	SessionsSubdir        string   `json:"sessions_subdir,omitempty"`
	DBFile                string   `json:"db_file,omitempty"`
	TranscriptRelTemplate string   `json:"transcript_rel_template,omitempty"`
	FileExt               string   `json:"file_ext,omitempty"`
	ExcludeDirs           []string `json:"exclude_dirs,omitempty"`
	ExcludeIDPrefixes     []string `json:"exclude_id_prefixes,omitempty"`
	ExcludeIDs            []string `json:"exclude_ids,omitempty"`
	IDFromFilenameRegex   string   `json:"id_from_filename_regex,omitempty"`
	SessionIDRegex        string   `json:"session_id_regex,omitempty"`
	TranscriptGlob        string   `json:"transcript_glob,omitempty"`
	IDPrefix              string   `json:"id_prefix,omitempty"`
	LiveMarkersSubdir     string   `json:"live_markers_subdir,omitempty"`
}

type ResumeConfig struct {
	Command                string `json:"command,omitempty"`
	CommandWithInstruction string `json:"command_with_instruction,omitempty"`
}

type RecordsConfig struct {
	PeekLines            int      `json:"peek_lines,omitempty"`
	TypePath             string   `json:"type_path,omitempty"`
	SubtypePath          string   `json:"subtype_path,omitempty"`
	TimestampPath        string   `json:"timestamp_path,omitempty"`
	MetaType             string   `json:"meta_type,omitempty"`
	MetaFirstOnly        bool     `json:"meta_first_only,omitempty"`
	MetaTimestampPath    string   `json:"meta_timestamp_path,omitempty"`
	CwdPath              string   `json:"cwd_path,omitempty"`
	VersionPaths         []string `json:"version_paths,omitempty"`
	SubagentPath         string   `json:"subagent_path,omitempty"`
	SummaryType          string   `json:"summary_type,omitempty"`
	SummaryPath          string   `json:"summary_path,omitempty"`
	RolePath             string   `json:"role_path,omitempty"`
	TextPaths            []string `json:"text_paths,omitempty"`
	TextBlockTypes       []string `json:"text_block_types,omitempty"`
	TurnTypes            []string `json:"turn_types,omitempty"`
	TurnRoles            []string `json:"turn_roles,omitempty"`
	SkipTextPrefixes     []string `json:"skip_text_prefixes,omitempty"`
	InjectedRoles        []string `json:"injected_roles,omitempty"`
	InjectedUserPrefixes []string `json:"injected_user_prefixes,omitempty"`
	InjectedUserRegexes  []string `json:"injected_user_regexes,omitempty"`
	InjectedKind         string   `json:"injected_kind,omitempty"`
	ToolOutputKinds      []string `json:"tool_output_kinds,omitempty"`
	CountFullTurns       bool     `json:"count_full_turns,omitempty"`
}

type UsageConfig struct {
	Mode                 string `json:"mode,omitempty"` // "per-record" | "cumulative"
	RecordType           string `json:"record_type,omitempty"`
	ModelRecordType      string `json:"model_record_type,omitempty"`
	ModelPath            string `json:"model_path,omitempty"`
	DirectEventType      string `json:"direct_event_type,omitempty"`
	EventIDPath          string `json:"event_id_path,omitempty"`
	UsagePath            string `json:"usage_path,omitempty"`
	DirectUsagePath      string `json:"direct_usage_path,omitempty"`
	CumulativeType       string `json:"cumulative_type,omitempty"`
	CumulativePath       string `json:"cumulative_path,omitempty"`
	DurationType         string `json:"duration_type,omitempty"`
	DurationPath         string `json:"duration_path,omitempty"`
	InputTokens          string `json:"input_tokens,omitempty"`
	OutputTokens         string `json:"output_tokens,omitempty"`
	CacheReadTokens      string `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens     string `json:"cache_write_tokens,omitempty"`
	ReasoningTokens      string `json:"reasoning_tokens,omitempty"`
	TotalTokens          string `json:"total_tokens,omitempty"`
	SubtractCachedFromIn bool   `json:"subtract_cached_from_input,omitempty"`
}

type AssetsConfig struct {
	RecordTypeFilter  string   `json:"record_type_filter,omitempty"`
	BinaryRecordType  string   `json:"binary_record_type,omitempty"`
	BinaryObjectPath  string   `json:"binary_object_path,omitempty"`
	ContentArrayPath  string   `json:"content_array_path,omitempty"`
	ContentBlockTypes []string `json:"content_block_types,omitempty"`
	ContentBlockMode  string   `json:"content_block_mode,omitempty"` // "anthropic-source" | ""
	BlockRefKey       string   `json:"block_ref_key,omitempty"`
	AttachmentPaths   []string `json:"attachment_paths,omitempty"`
}

// Compile validates a profile and compiles its regex patterns.
func (p *Profile) Compile() error {
	if p.Schema != Schema {
		return fmt.Errorf("harness profile %q has unsupported schema %q (want %q)", p.Tool, p.Schema, Schema)
	}
	p.Tool = strings.TrimSpace(p.Tool)
	if p.Tool == "" {
		return fmt.Errorf("harness profile is missing required field 'tool'")
	}
	if p.Driver != DriverJSONLTree && p.Driver != DriverSQLiteStore {
		return fmt.Errorf("harness profile %q has unsupported driver %q", p.Tool, p.Driver)
	}
	if p.Discovery.IDFromFilenameRegex != "" {
		re, err := regexp.Compile(p.Discovery.IDFromFilenameRegex)
		if err != nil {
			return fmt.Errorf("harness profile %q id_from_filename_regex: %w", p.Tool, err)
		}
		p.filenameIDRe = re
	}
	if p.Discovery.SessionIDRegex != "" {
		re, err := regexp.Compile(p.Discovery.SessionIDRegex)
		if err != nil {
			return fmt.Errorf("harness profile %q session_id_regex: %w", p.Tool, err)
		}
		p.sessionIDRe = re
	}
	p.injectedUserRes = nil
	for _, pat := range p.Records.InjectedUserRegexes {
		re, err := regexp.Compile(pat)
		if err != nil {
			return fmt.Errorf("harness profile %q injected_user_regexes %q: %w", p.Tool, pat, err)
		}
		p.injectedUserRes = append(p.injectedUserRes, re)
	}
	for kind, rawClass := range p.AssayKinds {
		var c assay.Class
		if err := c.UnmarshalText([]byte(rawClass)); err != nil {
			return fmt.Errorf("harness profile %q assay_kinds[%q]: %w", p.Tool, kind, err)
		}
	}
	return nil
}

func (p *Profile) FilenameIDRegex() *regexp.Regexp   { return p.filenameIDRe }
func (p *Profile) SessionIDRegex() *regexp.Regexp    { return p.sessionIDRe }
func (p *Profile) InjectedUserRes() []*regexp.Regexp { return p.injectedUserRes }

// ResolveDefaultRoot expands a leading "~" against the current user's home dir.
func (p *Profile) ResolveDefaultRoot() string {
	raw := strings.TrimSpace(p.Discovery.DefaultRoot)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		if home != "" {
			parts := strings.Split(strings.ReplaceAll(raw[2:], `\`, "/"), "/")
			resolved := filepath.Join(append([]string{home}, parts...)...)
			if absolute, err := filepath.Abs(resolved); err == nil {
				return filepath.Clean(absolute)
			}
			return filepath.Clean(resolved)
		}
	}
	resolved := filepath.FromSlash(raw)
	if filepath.IsAbs(resolved) {
		if absolute, err := filepath.Abs(resolved); err == nil {
			return filepath.Clean(absolute)
		}
		return filepath.Clean(resolved)
	}
	base := ""
	if p.Source != "" && p.Source != "builtin" {
		if source, err := filepath.Abs(p.Source); err == nil {
			base = filepath.Dir(source)
		}
	}
	if base == "" {
		base, _ = os.Getwd()
	}
	absolute, err := filepath.Abs(filepath.Join(base, resolved))
	if err != nil {
		return filepath.Clean(filepath.Join(base, resolved))
	}
	return filepath.Clean(absolute)
}

// FormatResume renders the configured resume command for id and optional quoted instruction.
func (p *Profile) FormatResume(id, quotedInstruction string) string {
	tmpl := p.Resume.Command
	if quotedInstruction != "" && p.Resume.CommandWithInstruction != "" {
		tmpl = p.Resume.CommandWithInstruction
	}
	if tmpl == "" {
		return fmt.Sprintf("%s %s", p.Tool, id)
	}
	out := strings.ReplaceAll(tmpl, "{{id}}", id)
	out = strings.ReplaceAll(out, "{{instruction}}", quotedInstruction)
	return out
}

// Parse decodes and validates one harness profile JSON payload.
func Parse(raw []byte, source string) (*Profile, error) {
	var p Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("parse harness profile %s: %w", source, err)
	}
	if err := p.Compile(); err != nil {
		return nil, err
	}
	p.Source = source
	return &p, nil
}

// --- Active registry --------------------------------------------------------

var (
	regMu    sync.RWMutex
	profiles = map[core.Tool]*Profile{}
)

func init() {
	if err := ResetBuiltins(); err != nil {
		panic(fmt.Sprintf("midden: failed to load built-in harness profiles: %v", err))
	}
	// Apply user overrides from MIDDEN_HARNESS_DIR if configured at process startup.
	if dir := strings.TrimSpace(os.Getenv("MIDDEN_HARNESS_DIR")); dir != "" {
		_ = LoadDir(dir)
	}
}

// ResetBuiltins reloads only the embedded default harness profiles and syncs
// their version ranges and assay record kinds.
func ResetBuiltins() error {
	entries, err := fs.ReadDir(builtinProfilesFS, "profiles")
	if err != nil {
		return err
	}
	loaded := make(map[core.Tool]*Profile, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := builtinProfilesFS.ReadFile("profiles/" + entry.Name())
		if err != nil {
			return err
		}
		p, err := Parse(raw, "builtin")
		if err != nil {
			return err
		}
		loaded[core.Tool(p.Tool)] = p
	}
	regMu.Lock()
	profiles = loaded
	regMu.Unlock()
	applyAllMetadata(loaded)
	return nil
}

// LoadDir overlays every *.json harness profile from dir onto the active
// registry. Invalid JSON or schema errors fail closed without applying partial
// updates.
func LoadDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var pending []*Profile
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read harness profile %s: %w", path, err)
		}
		p, err := Parse(raw, path)
		if err != nil {
			return err
		}
		pending = append(pending, p)
	}
	regMu.Lock()
	for _, p := range pending {
		profiles[core.Tool(p.Tool)] = p
	}
	snapshot := make(map[core.Tool]*Profile, len(profiles))
	for k, v := range profiles {
		snapshot[k] = v
	}
	regMu.Unlock()
	applyAllMetadata(snapshot)
	return nil
}

// RegisterProfile installs or overrides a single validated profile in memory.
func RegisterProfile(p *Profile) error {
	if p == nil {
		return fmt.Errorf("nil harness profile")
	}
	if err := p.Compile(); err != nil {
		return err
	}
	regMu.Lock()
	profiles[core.Tool(p.Tool)] = p
	regMu.Unlock()
	applyMetadata(p)
	return nil
}

// Get returns the active profile for tool, or nil if none is registered.
func Get(tool core.Tool) *Profile {
	regMu.RLock()
	defer regMu.RUnlock()
	return profiles[tool]
}

// All returns every active harness profile sorted by tool name.
func All() []*Profile {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]*Profile, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tool < out[j].Tool })
	return out
}

// IsBuiltinTool reports whether tool is one of the four built-in source stores.
func IsBuiltinTool(tool core.Tool) bool {
	return tool == core.ToolCopilot ||
		tool == core.ToolClaude ||
		tool == core.ToolOpencode ||
		tool == core.ToolCodex
}

// IsActiveSourceTool reports whether tool has an active profile that Core can
// read. Built-ins remain active profiles, while custom third-party profiles
// are accepted only for the generic JSONL-tree driver.
func IsActiveSourceTool(tool core.Tool) bool {
	p := Get(tool)
	if p == nil {
		return false
	}
	return IsBuiltinTool(tool) || p.Driver == DriverJSONLTree
}

// IsActiveCustomJSONLTool reports whether tool is a custom JSONL-tree profile,
// distinct from built-in source-store profiles.
func IsActiveCustomJSONLTool(tool core.Tool) bool {
	p := Get(tool)
	return p != nil && !IsBuiltinTool(tool) && p.Driver == DriverJSONLTree
}

// ActiveSourceTools returns the active tools exposed as MCP/CLI sources,
// preserving the validated profile registry as the only source of truth.
func ActiveSourceTools() []core.Tool {
	out := make([]core.Tool, 0)
	seen := map[core.Tool]bool{}
	for _, p := range All() {
		tool := core.Tool(p.Tool)
		if seen[tool] || !IsActiveSourceTool(tool) {
			continue
		}
		seen[tool] = true
		out = append(out, tool)
	}
	return out
}

// IsSafeDiscoveryEnvName verifies that a discovery binding is an explicit
// MIDDEN_* source-store path and is not a credential-shaped name or reserved
// state/harness/global built-in binding.
func IsSafeDiscoveryEnvName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" ||
		name == "MIDDEN_HOME" ||
		name == "MIDDEN_HARNESS_DIR" ||
		name == "MIDDEN_CLAUDE_ROOT" ||
		name == "MIDDEN_COPILOT_ROOT" ||
		name == "MIDDEN_CODEX_ROOT" ||
		name == "MIDDEN_OPENCODE_DB" {
		return false
	}
	return safeDiscoveryEnvName.MatchString(name) &&
		sourceDiscoveryEnvName.MatchString(name) &&
		!credentialDiscoveryEnvName.MatchString(name)
}

// ActiveSafeDiscoveryEnvNames returns declared source-store environment names
// for active built-in overrides and active custom JSONL profiles.
func ActiveSafeDiscoveryEnvNames() []string {
	names := map[string]bool{}
	for _, p := range All() {
		tool := core.Tool(p.Tool)
		if !IsActiveCustomJSONLTool(tool) {
			continue
		}
		name := strings.TrimSpace(p.Discovery.EnvVar)
		if IsSafeDiscoveryEnvName(name) {
			names[name] = true
		}
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ToolForIDPrefix matches an identifier against declared profile id_prefix rules.
func ToolForIDPrefix(id string) (core.Tool, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	for tool, p := range profiles {
		if p.Discovery.IDPrefix != "" && strings.HasPrefix(id, p.Discovery.IDPrefix) {
			return tool, true
		}
	}
	return "", false
}

func applyAllMetadata(items map[core.Tool]*Profile) {
	for _, p := range items {
		applyMetadata(p)
	}
}

func applyMetadata(p *Profile) {
	tool := core.Tool(p.Tool)
	if p.TestedVersions[0] != "" && p.TestedVersions[1] != "" {
		core.SetTestedVersions(tool, p.TestedVersions)
	}
	for kind, rawClass := range p.AssayKinds {
		var c assay.Class
		if c.UnmarshalText([]byte(rawClass)) == nil {
			assay.RegisterKind(kind, c)
		}
	}
}

// --- Dot-path JSON extraction helpers ---------------------------------------

// PathValue traverses dot-separated keys (e.g. "payload.info.total_token_usage")
// inside a decoded JSON object map. An empty path returns obj itself.
func PathValue(obj map[string]any, dotPath string) (any, bool) {
	if obj == nil {
		return nil, false
	}
	if dotPath == "" {
		return obj, true
	}
	var cur any = obj
	for _, part := range strings.Split(dotPath, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[part]
		if !exists || v == nil {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func PathString(obj map[string]any, dotPath string) string {
	v, ok := PathValue(obj, dotPath)
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func PathMap(obj map[string]any, dotPath string) map[string]any {
	v, ok := PathValue(obj, dotPath)
	if !ok {
		return nil
	}
	m, _ := v.(map[string]any)
	return m
}

func PathExists(obj map[string]any, dotPath string) bool {
	if dotPath == "" {
		return false
	}
	_, ok := PathValue(obj, dotPath)
	return ok
}

func PathInt64(obj map[string]any, dotPath string) int64 {
	v, ok := PathValue(obj, dotPath)
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i
		}
	}
	return 0
}

// ExtractText pulls readable prose from a JSON value at dotPath: either a
// plain string or an array of block objects whose "type" is in allowedBlockTypes.
func ExtractText(obj map[string]any, paths, allowedBlockTypes []string) string {
	allowed := make(map[string]bool, len(allowedBlockTypes))
	for _, t := range allowedBlockTypes {
		allowed[t] = true
	}
	for _, p := range paths {
		v, ok := PathValue(obj, p)
		if !ok {
			continue
		}
		switch val := v.(type) {
		case string:
			if strings.TrimSpace(val) != "" {
				return val
			}
		case []any:
			var parts []string
			for _, item := range val {
				block, ok := item.(map[string]any)
				if !ok {
					continue
				}
				btype, _ := block["type"].(string)
				if len(allowed) > 0 && !allowed[btype] {
					continue
				}
				if text, _ := block["text"].(string); strings.TrimSpace(text) != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n")
			}
		}
	}
	return ""
}

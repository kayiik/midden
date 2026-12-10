package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
)

func selectSession(tool, id string, positional []string) (core.Session, error) {
	var empty core.Session
	scope := core.Scope{IncludeNoise: true}
	if tool != "" {
		kind := core.Tool(tool)
		if !core.KnownTool(kind) {
			return empty, fmt.Errorf("unknown source tool")
		}
		scope.Tools = []core.Tool{kind}
	}
	if id != "" {
		if len(positional) > 0 {
			return empty, fmt.Errorf("use --session or one positional identifier, not both")
		}
		scope.IDs = []string{id}
	} else {
		if len(positional) != 1 {
			return empty, fmt.Errorf("supply --session ID or one identifier/prefix")
		}
		scope.IDPrefix = positional[0]
	}
	rows, errs := adapter.Collect(scope)
	matches := []core.Session{}
	for _, row := range rows {
		if scope.Match(row) {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		messages := []string{}
		for _, err := range errs {
			messages = append(messages, err.Error())
		}
		return empty, fmt.Errorf("session is unavailable or ambiguous (matches=%d; source diagnostics=%s)", len(matches), strings.Join(messages, "; "))
	}
	reportErrs(errs)
	warnVersion(matches[0])
	return matches[0], nil
}

func warnVersion(s core.Session) {
	if _, warning := s.Compatibility(); warning != "" {
		reportErrs([]error{fmt.Errorf("%s", warning)})
	}
}

func deduplicateCompatibilityWarnings(sessions []core.Session) []string {
	type warningKey struct {
		tool   core.Tool
		status string
		low    string
		high   string
	}
	type warningGroup struct {
		count    int
		versions map[string]bool
	}
	groups := map[warningKey]*warningGroup{}
	for _, session := range sessions {
		status, warning := session.Compatibility()
		if warning == "" {
			continue
		}
		low, high, _ := core.TestedVersionRange(session.Tool)
		key := warningKey{tool: session.Tool, status: status, low: low, high: high}
		group := groups[key]
		if group == nil {
			group = &warningGroup{versions: map[string]bool{}}
			groups[key] = group
		}
		group.count++
		if session.Version != "" {
			group.versions[session.Version] = true
		}
	}
	keys := make([]warningKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].tool != keys[j].tool {
			return keys[i].tool < keys[j].tool
		}
		if keys[i].status != keys[j].status {
			return keys[i].status < keys[j].status
		}
		if keys[i].low != keys[j].low {
			return keys[i].low < keys[j].low
		}
		return keys[i].high < keys[j].high
	})
	warnings := make([]string, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		switch key.status {
		case "untested":
			versions := make([]string, 0, len(group.versions))
			for version := range group.versions {
				versions = append(versions, version)
			}
			sort.Strings(versions)
			rangeText := ""
			if key.low != "" || key.high != "" {
				rangeText = fmt.Sprintf(" (tested %s to %s)", key.low, key.high)
			}
			warnings = append(warnings, fmt.Sprintf("%s: %d session(s) written by untested version(s) %s%s", key.tool, group.count, strings.Join(versions, ", "), rangeText))
		case "unknown":
			rangeText := "; no tested writer-version range is declared"
			if key.low != "" || key.high != "" {
				rangeText = fmt.Sprintf(" (tested %s to %s)", key.low, key.high)
			}
			warnings = append(warnings, fmt.Sprintf("%s: %d session(s) with unknown or missing writer version%s", key.tool, group.count, rangeText))
		}
	}
	return warnings
}

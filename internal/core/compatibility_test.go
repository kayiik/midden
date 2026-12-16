package core

import (
	"strings"
	"testing"
)

func TestRecordedVersionCompatibility(t *testing.T) {
	for _, tc := range []struct {
		tool          Tool
		version, want string
	}{
		{ToolClaude, "2.1.232", "untested"}, {ToolClaude, "2.1.233", "tested"},
		{ToolClaude, "2.1.272", "tested"}, {ToolClaude, "2.1.273", "untested"},
		{ToolCopilot, "1.0.9", "untested"}, {ToolCopilot, "1.0.92-3", "tested"},
		{ToolCodex, "0.150.0-alpha.12.2", "tested"}, {ToolCodex, "0.163.0", "untested"},
		{ToolOpencode, "v1.19.0+local.1", "tested"}, {ToolOpencode, "", "unknown"},
		{ToolOpencode, "not-a-version", "unknown"}, {ToolCodex, "0.162.1-01", "unknown"},
	} {
		s := Session{Tool: tc.tool, ID: "fixture", Version: tc.version}
		status, warning := s.Compatibility()
		if status != tc.want || (warning == "") != (status == "tested") {
			t.Errorf("%s %q: %s, %q; want %s", tc.tool, tc.version, status, warning, tc.want)
		}
	}
}

func TestUnknownWriterVersionDoesNotEchoAnUnrecognisedValue(t *testing.T) {
	_, warning := (Session{Tool: ToolCodex, ID: "fixture", Version: "synthetic-private-value"}).Compatibility()
	if strings.Contains(warning, "synthetic-private-value") {
		t.Fatal("unrecognised writer metadata was echoed")
	}
}

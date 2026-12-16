package assay

import (
	"encoding/json"
	"strings"
)

// Tool arguments stay recorded data. Do not turn them into executable argv.
func claudeToolCalls(payload []byte) (string, string, bool) {
	var record struct {
		Message struct {
			Content []struct {
				Type, Text, Name string
				Input            json.RawMessage
			}
		}
	}
	if json.Unmarshal(payload, &record) != nil {
		return "", "", false
	}
	prose, calls := []string{}, []string{}
	for _, block := range record.Message.Content {
		switch block.Type {
		case "text":
			prose = append(prose, block.Text)
		case "tool_use":
			calls = append(calls, "Tool call: "+block.Name+"\n"+string(block.Input))
		}
	}
	return strings.Join(prose, "\n"), strings.Join(calls, "\n"), len(calls) > 0
}

func toolCallText(kind string, payload []byte) string {
	switch kind {
	case "tool.execution_start":
		var record struct {
			Data struct {
				ToolName  string
				Arguments json.RawMessage
			}
		}
		if json.Unmarshal(payload, &record) == nil {
			return "Tool call: " + record.Data.ToolName + "\n" + string(record.Data.Arguments)
		}
	case "tool":
		var record struct {
			Tool  string
			State struct {
				Input         json.RawMessage
				Output, Error string
			}
		}
		if json.Unmarshal(payload, &record) == nil {
			parts := []string{"Tool call: " + record.Tool}
			if len(record.State.Input) > 0 {
				parts = append(parts, string(record.State.Input))
			}
			if record.State.Output != "" {
				parts = append(parts, "Recorded output:\n"+record.State.Output)
			}
			if record.State.Error != "" {
				parts = append(parts, "Recorded error:\n"+record.State.Error)
			}
			return strings.Join(parts, "\n")
		}
	}
	return ""
}

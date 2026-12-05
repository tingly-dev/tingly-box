package runtime

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// sdkToolsToDefinitions converts SDK []*mcp.Tool to the internal
// []ToolDefinition used by every source transport.
func sdkToolsToDefinitions(sdkTools []*mcp.Tool) []ToolDefinition {
	defs := make([]ToolDefinition, 0, len(sdkTools))
	for _, t := range sdkTools {
		if t == nil {
			continue
		}
		def := ToolDefinition{
			Name:        t.Name,
			Description: t.Description,
		}
		// InputSchema from the SDK is any (map[string]any or json.RawMessage).
		if t.InputSchema != nil {
			if raw, ok := t.InputSchema.(json.RawMessage); ok {
				def.InputSchema = raw
			} else if b, err := json.Marshal(t.InputSchema); err == nil {
				def.InputSchema = b
			}
		}
		if t.OutputSchema != nil {
			def.OutputSchema, _ = json.Marshal(t.OutputSchema)
		}
		if t.Annotations != nil {
			def.Annotations, _ = json.Marshal(t.Annotations)
		}
		defs = append(defs, def)
	}
	return defs
}

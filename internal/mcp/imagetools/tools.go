// Package imagetools is the Images MCP source: Tingly Box's image generation
// and editing as two ordinary MCP tools, image_generate and image_edit
// (.design/image-mcp.md). It runs in process; every call goes through the
// gateway's own image route via Backend, so rule routing, vendor adapters,
// usage tracking and saving behave exactly as for an HTTP client.
package imagetools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/internal/imagestore"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// Operation is the gateway image surface a call uses.
type Operation string

const (
	OpGenerate Operation = "generate"
	OpEdit     Operation = "edit"
)

// Model is a request model of an active image rule.
type Model struct {
	Name      string   `json:"name"`
	Providers []string `json:"providers,omitempty"`
}

// Backend is the gateway side the tools call. The server implements it by
// dispatching to /tingly/imagegen/v1/images/{generations,edits} in process.
type Backend interface {
	// Models lists the active image rules. Whether a vendor can edit is not
	// known here: the route's adapter refuses it with its own error.
	Models() []Model
	// Do sends one OpenAI Images JSON body and returns the HTTP status, the
	// response body and where each image was saved.
	Do(ctx context.Context, op Operation, body []byte) (int, []byte, *imagestore.SavedSink, error)
}

const (
	// CallTimeout bounds one call: image upstreams routinely take 30-120 s.
	CallTimeout = 300 * time.Second
	maxN        = 4
	maxInputs   = 5
	// maxInputBytes caps one input image; maxTotalInputBytes all of them
	// together (the multipart edit route's cap).
	maxInputBytes      = 20 << 20
	maxTotalInputBytes = 32 << 20
	previewMaxEdge     = 1024
)

// Tools implements mcpruntime.InProcessTools.
type Tools struct {
	backend Backend
}

var _ mcpruntime.InProcessTools = (*Tools)(nil)

// New returns the Images tools over backend.
func New(backend Backend) *Tools { return &Tools{backend: backend} }

// CallTimeout implements mcpruntime.InProcessTools.
func (t *Tools) CallTimeout() time.Duration { return CallTimeout }

const modelHelp = "`model` is optional. Omit it to use the default image model. If it is missing or not valid, the error lists the models you can use; call again with one of them."

const outputHelp = "Absolute file path to also write the result to (parent folder must exist; an existing image there is replaced; any other file is not). With n > 1 the files get -1, -2… before the extension. If the extension doesn't match the image format, it is corrected and the actual path is returned."

func commonProperties() map[string]any {
	return map[string]any{
		"prompt":            map[string]any{"type": "string", "description": "What the image should show (or, for an edit, what to change)."},
		"model":             map[string]any{"type": "string", "description": modelHelp},
		"size":              map[string]any{"type": "string", "description": "WIDTHxHEIGHT such as 1024x1024, or auto (default). Which sizes work depends on the model."},
		"quality":           map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "auto"}, "description": "Default auto."},
		"n":                 map[string]any{"type": "integer", "minimum": 1, "maximum": maxN, "description": "Number of images, 1-4. Default 1."},
		"output_format":     map[string]any{"type": "string", "enum": []string{"gif", "svg"}, "description": "Optional native animation or vector output. Requires model access. Codex: GIF only. GIF cannot use a mask. SVG requires n=1. Omit for the normal image format."},
		"frame_count":       map[string]any{"type": "integer", "minimum": 2, "maximum": 16, "description": "GIF only. Default 9."},
		"frame_duration_ms": map[string]any{"type": "integer", "minimum": 20, "maximum": 2000, "description": "GIF only. Default 200 ms."},
		"output":            map[string]any{"type": "string", "description": outputHelp},
		"preview":           map[string]any{"type": "boolean", "description": "Return a small preview of each image so you can see it (default true). Set false when you only need the files."},
	}
}

// ListTools implements mcpruntime.InProcessTools. The definitions are fixed
// (D5a: no model names), so they are built once.
func (t *Tools) ListTools(context.Context) ([]mcpruntime.ToolDefinition, error) {
	return definitions(), nil
}

var definitions = sync.OnceValue(func() []mcpruntime.ToolDefinition {
	annotations, _ := json.Marshal(map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": true})

	genProps := commonProperties()
	genSchema, _ := json.Marshal(map[string]any{"type": "object", "properties": genProps, "required": []string{"prompt"}})

	editProps := commonProperties()
	editProps["images"] = map[string]any{
		"type": "array", "minItems": 1, "maxItems": maxInputs,
		"items":       map[string]any{"type": "string"},
		"description": "1-5 input images, each an absolute file path or a data URL / base64 string. Relative paths and http(s) URLs are refused.",
	}
	editProps["mask"] = map[string]any{"type": "string", "description": "Optional mask, same forms as images: transparent pixels mark the area to change."}
	editSchema, _ := json.Marshal(map[string]any{"type": "object", "properties": editProps, "required": []string{"prompt", "images"}})

	return []mcpruntime.ToolDefinition{
		{
			Name:        mcptools.ImageGenerateToolName,
			Description: "Generate images from a text prompt with the image models set up in Tingly Box. Each image is saved to a file whose absolute path is returned. " + modelHelp,
			InputSchema: genSchema,
			Annotations: annotations,
		},
		{
			Name:        mcptools.ImageEditToolName,
			Description: "Edit images (files by absolute path, or data URLs) from a text prompt, optionally only inside a mask, with the image models set up in Tingly Box. Each result is saved to a file whose absolute path is returned. " + modelHelp,
			InputSchema: editSchema,
			Annotations: annotations,
		},
	}
})

type callArgs struct {
	OutputFormat  string   `json:"output_format"`
	FrameCount    *int64   `json:"frame_count"`
	FrameDuration *int64   `json:"frame_duration_ms"`
	Prompt        string   `json:"prompt"`
	Model         string   `json:"model"`
	Size          string   `json:"size"`
	Quality       string   `json:"quality"`
	N             *int     `json:"n"`
	Output        string   `json:"output"`
	Preview       *bool    `json:"preview"`
	Images        []string `json:"images"`
	Mask          string   `json:"mask"`
}

// CallTool implements mcpruntime.InProcessTools. Every failure is an error
// tool result the agent can read, never a protocol error.
func (t *Tools) CallTool(ctx context.Context, toolName string, arguments string) (coretool.ToolResult, error) {
	var op Operation
	switch toolName {
	case mcptools.ImageGenerateToolName:
		op = OpGenerate
	case mcptools.ImageEditToolName:
		op = OpEdit
	default:
		return coretool.ToolResult{}, fmt.Errorf("unknown tool %q", toolName)
	}
	var args callArgs
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return errorResult("invalid arguments: %v", err), nil
		}
	}
	return t.call(ctx, op, args), nil
}

func errorResult(format string, a ...any) coretool.ToolResult {
	return coretool.ErrorToolResult(fmt.Sprintf(format, a...))
}

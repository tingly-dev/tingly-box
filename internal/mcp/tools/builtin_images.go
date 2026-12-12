package tools

// The Images source exposes Tingly Box's image generation and editing to MCP
// clients (.design/image-mcp.md). It is an ordinary MCP source that runs in
// process; the tools live in internal/mcp/imagetools.

const (
	BuiltinImagesSourceID   = "images"
	BuiltinImagesSourceName = "Built-in Images"

	ImageGenerateToolName = "image_generate"
	ImageEditToolName     = "image_edit"

	// TransportInProcess marks a source whose tools are Go handlers registered
	// with the runtime, not a subprocess or a remote server.
	TransportInProcess = "inprocess"
)

// DefaultBuiltinImageToolNames returns the Images source's tool names.
func DefaultBuiltinImageToolNames() []string {
	return []string{ImageGenerateToolName, ImageEditToolName}
}

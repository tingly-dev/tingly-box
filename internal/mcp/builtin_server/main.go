package builtinserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/tingly-dev/tingly-box/internal/webtools"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
)

// The stdio MCP server is a thin adapter: the web-tool backends, selection,
// readiness, schemas and rendering all live in internal/webtools. This file only
// registers mcp_web_search / mcp_web_fetch and forwards each call to
// webtools.Call with the process environment (the only env the stdio server sees).

// Serve starts the builtin MCP server on stdio.
func Serve() error {
	mcpServer := server.NewMCPServer("tingly-box-builtin", "1.0.0", server.WithToolCapabilities(true))
	for _, def := range webtools.Definitions() {
		tool := mcp.Tool{Name: def.Name, Description: def.Description}
		if err := setToolInputSchema(&tool, def.InputSchema); err != nil {
			return fmt.Errorf("failed to build %s schema: %w", def.Name, err)
		}
		switch def.Name {
		case webtools.ToolWebSearch:
			mcpServer.AddTool(tool, handleWebSearch)
		case webtools.ToolWebFetch:
			mcpServer.AddTool(tool, handleWebFetch)
		}
	}

	// Serve stdio (blocking call)
	if err := server.ServeStdio(mcpServer); err != nil {
		return fmt.Errorf("error serving MCP server: %w", err)
	}

	return nil
}

// setToolInputSchema sets the input schema for a tool.
func setToolInputSchema(tool *mcp.Tool, schema map[string]interface{}) error {
	schemaBytes, err := json.Marshal(schema)
	if err != nil {
		return err
	}

	var inputSchema mcp.ToolInputSchema
	if err := json.Unmarshal(schemaBytes, &inputSchema); err != nil {
		return err
	}

	tool.InputSchema = inputSchema
	return nil
}

// handleWebSearch implements the web search tool handler.
func handleWebSearch(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args, ok := req.Params.Arguments.(map[string]interface{})
	if !ok {
		return toolError("invalid arguments"), nil
	}

	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return toolError("query is required"), nil
	}

	env := webtools.EnvFromOS()
	result, err := webtools.Call(ctx, env, webtools.ToolWebSearch, args)
	if err != nil {
		return toolError(webproxy.Scrub(err.Error(), env)), nil
	}
	return toolText(result), nil
}

// handleWebFetch implements the web fetch tool handler.
func handleWebFetch(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args, ok := req.Params.Arguments.(map[string]interface{})
	if !ok {
		return toolError("invalid arguments"), nil
	}

	url, ok := args["url"].(string)
	if !ok || strings.TrimSpace(url) == "" {
		return toolError("url is required"), nil
	}

	env := webtools.EnvFromOS()
	result, err := webtools.Call(ctx, env, webtools.ToolWebFetch, args)
	if err != nil {
		return toolError(webproxy.Scrub(err.Error(), env)), nil
	}
	return toolText(result), nil
}

func toolText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{mcp.TextContent{Type: "text", Text: text}}}
}

func toolError(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{mcp.TextContent{Type: "text", Text: "Error: " + text}},
		IsError: true,
	}
}

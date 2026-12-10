package claude

import "github.com/tingly-dev/tingly-box/agentboot"

// EnvEnableToolSearch, "false", makes Claude Code offer MCP tools with the
// first model request instead of behind its ToolSearch tool.
const EnvEnableToolSearch = "ENABLE_TOOL_SEARCH"

// toolGroups are Claude Code's own tools in each neutral group.
var toolGroups = map[agentboot.ToolGroup][]string{
	agentboot.ToolShell:        {"Bash"},
	agentboot.ToolFiles:        {"Write", "Edit"},
	agentboot.ToolSearch:       {"Glob", "Grep"},
	agentboot.ToolSubagents:    {"Agent", "Task"},
	agentboot.ToolWeb:          {"WebFetch", "WebSearch"},
	agentboot.ToolNotebook:     {"NotebookEdit"},
	agentboot.ToolAskUser:      {"AskUserQuestion"},
	agentboot.ToolCrossSession: {toolSendMessage, toolListAgents},
	agentboot.ToolScheduling:   {"CronCreate", "CronDelete", "CronList", "ScheduleWakeup", "RemoteTrigger"},
}

// disallowedTools is --disallowedTools: the caller's own names, then the
// tools of each group turned off, in order.
func disallowedTools(opts agentboot.ExecutionOptions) []string {
	out := append([]string(nil), opts.DisallowedTools...)
	for _, g := range opts.ToolsOff {
		out = append(out, toolGroups[g]...)
	}
	return out
}

// allowedTools is --allowedTools: the caller's own names, then every tool of
// each host tool server that needs no approval.
func allowedTools(opts agentboot.ExecutionOptions) []string {
	out := append([]string(nil), opts.AllowedTools...)
	for _, server := range opts.HostToolsAllowed {
		out = append(out, "mcp__"+server)
	}
	return out
}

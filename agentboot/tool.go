package agentboot

// ToolGroup names a group of an agent's own tools a host can turn off
// (ExecutionOptions.ToolsOff); the adapter knows which tools are in it.
type ToolGroup string

const (
	ToolShell        ToolGroup = "shell"         // run commands
	ToolFiles        ToolGroup = "files"         // write and edit files
	ToolSearch       ToolGroup = "search"        // find files and text
	ToolSubagents    ToolGroup = "subagents"     // start subagents
	ToolWeb          ToolGroup = "web"           // fetch and search the web
	ToolNotebook     ToolGroup = "notebook"      // edit notebooks
	ToolAskUser      ToolGroup = "ask_user"      // ask the user a question of its own
	ToolCrossSession ToolGroup = "cross_session" // message or list other sessions
	ToolScheduling   ToolGroup = "scheduling"    // the agent's own schedulers
)

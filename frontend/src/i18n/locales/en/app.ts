// App shell and shared copy: navigation, system settings, help, login, onboarding
export default {
  "logViewer": {
    "copyDetails": "Copy full log",
    "views": "Log views",
    "debugMode": "Debug mode",
    "tabs": {
      "requests": "Model requests",
      "usage": "Usage",
      "system": "HTTP requests"
    },
    "search": "Search requests",
    "errorsOnly": "Errors only",
    "load": "Load",
    "customLimit": "Custom…",
    "customLimitTitle": "Number of rows to load",
    "customLimitInput": "Rows",
    "customLimitHelp": "Whole number, 1 to {{max}}.",
    "customLimitInvalid": "Enter a whole number from 1 to {{max}}.",
    "customLimitApply": "Apply",
    "customLimitCancel": "Cancel",
    "latest_one": "Latest {{count}}",
    "latest_other": "Latest {{count}}",
    "refreshing": "Refreshing…",
    "count_one": "{{count}} request",
    "count_other": "{{count}} requests",
    "countFiltered": "{{shown}} of {{total}} requests",
    "searchLogs": "Search logs",
    "allLevels": "All",
    "entries_one": "{{count}} entry",
    "entries_other": "{{count}} entries",
    "entriesFiltered": "{{shown}} of {{total}} entries",
    "refreshLogs": "Refresh logs",
    "autoRefresh": "Auto-refresh",
    "refreshNow": "Refresh now",
    "refreshRequests": "Refresh requests",
    "newRequests_one": "{{count}} new request",
    "newRequests_other": "{{count}} new requests",
    "columns": {
      "level": "Level",
      "message": "Message",
      "time": "Time",
      "agent": "Agent",
      "model": "Model",
      "provider": "Provider",
      "status": "Status",
      "latency": "Latency"
    },
    "loading": "Loading…",
    "noMatch": "No requests match these filters.",
    "empty": "No model requests in recent retained history.",
    "emptyAgent": "No requests from this agent yet. Once it sends one, it shows up here.",
    "loadFailed": "Failed to load requests",
    "detailGone": "Request details are no longer available in retained history.",
    "detailFailed": "Failed to load request detail",
    "error": "Error",
    "retryHint": "Use refresh to retry.",
    "loadingJourney": "Loading journey...",
    "usageHint": "Other days, charts and performance are in the Dashboard.",
    "openDashboard": "Open in Dashboard"
  },
  "common": {
    "back": "Back",
    "add": "Add",
    "cancel": "Cancel",
    "save": "Save",
    "delete": "Delete",
    "edit": "Edit",
    "duplicate": "Duplicate",
    "confirm": "Confirm",
    "loading": "Loading...",
    "enabled": "Enabled",
    "disabled": "Disabled",
    "active": "Active",
    "inactive": "Inactive",
    "close": "Close",
    "done": "Done",
    "applying": "Applying...",
    "advanced": "Advanced",
    "advancedCustomized": "{{count}} customised",
    "copy": "Copy",
    "copied": "Copied",
    "copyModelName": "Copy model name",
    "modelNameCopied": "Copied!",
    "refresh": "Refresh",
    "verify": "Verify",
    "saveChanges": "Save Changes",
    "success": "Success",
    "error": "Error",
    "warning": "Warning",
    "info": "Info",
    "on": "On",
    "off": "Off",
    "direct": "Direct",
    "theme": "Theme",
    "prompt": "Prompt",
    "and": "and",
    "clear": "Clear selection",
    "dismiss": "Dismiss",
    "moveDown": "Move down",
    "pinToTop": "Pin to top",
    "moveUp": "Move up",
    "saved": "Saved"
  },
  "mobile": {
    "tabBar": "Main navigation",
    "shell": {
      "title": "Interface",
      "desktop": "Desktop",
      "mobile": "Phone",
      "auto": "Auto",
      "hint": "Phone shows the phone layout on this device; Desktop shows the full interface. Remembered per browser."
    },
    "subPages": {
      "switch": "Switch page in {{title}}"
    },
    "modelPicker": {
      "backToProviders": "Back to providers"
    },
    "more": {
      "title": "More",
      "tab": "More",
      "manage": "Manage",
      "system": "System",
      "preferences": "Theme, language and feedback",
      "interface": "Interface",
      "useDesktop": "Use the desktop UI",
      "useDesktopHint": "Switch back to the full interface"
    }
  },
  "designWorkspace": {
    "search": "Search designs",
    "importArchive": "Import ZIP or PowerPoint",
    "archive": "Download ZIP",
    "archiveFull": "Download full ZIP",
    "claudeDesign": "Download for Claude Design",
    "claudeDesignNotes": "Saved for Claude Design. Some parts do not carry over (live data, local design systems or missing files); check the package before you share it.",
    "pptxRefused": "This PowerPoint file could not be converted. Check the file and try again.",
    "claudeDesignUnsupported": "Claude Design packages are not supported here. Export a project ZIP or a PowerPoint deck instead.",
    "importInvalid": "This file is not a project ZIP this server can import.",
    "archiveJournalSkipped": "The change log was skipped.",
    "archiveSystemsSkipped": "Standalone design systems were skipped.",
    "archiveFilesSkipped": "Skipped files: {{count}}.",
    "archivePartial": "Some items were skipped.",
    "enable": "Enable",
    "enableOpen": "Enable and open",
    "description": "Create and edit design projects. Drawings remain available when disabled.",
    "subtitle": "{{count}} designs",
    "trashHint": "Deleted designs can be restored from here.",
    "title": "Design",
    "projects": "All designs",
    "noMatch": "No designs match.",
    "showAll": "Show all ({{count}})",
    "showLess": "Show fewer",
    "error": "Could not open Tingly-Design. Check the connection and try again.",
    "retry": "Retry",
    "move": "Move to trash",
    "trash": "Trash",
    "conflict": "Project name already exists. Refresh and try again.",
    "actionError": "Could not complete the action. Check the project and try again.",
    "refreshError": "Action completed, but the list could not be refreshed.",
    "new": "New design",
    "recent": "Design",
    "unavailable": "This action is not available on this server."
  },
  "infer": {
    "custom": {
      "notFound": "Not found",
      "help": "A model already on this computer: an absolute .gguf path, a name in the Infer models folder, or org/repo[:file or quant] from the Hugging Face cache. Nothing is downloaded.",
      "helpMLX": "An MLX model folder already on this computer: an absolute folder path, a folder in the Infer models folder, or an MLX org/repo from the Hugging Face cache. Nothing is downloaded."
    },
    "card": {
      "notInstalled": "Not installed",
      "installing": "Installing {{pct}}%",
      "paused": "Paused",
      "failed": "Install failed",
      "install": "Install",
      "pause": "Pause",
      "resume": "Resume",
      "retry": "Retry"
    },
    "dialog": {
      "title": "Install {{model}}?",
      "installingTitle": "Installing {{model}}",
      "notInstalled": "{{model}} is not on this computer yet. Installing downloads {{size}} once; then it runs locally and is selected here.",
      "paused": "Paused at {{done}} of {{total}}. Resume continues the download.",
      "tooLarge": "This computer has less memory than this model needs; it may fail to load.",
      "tight": "It fits, but other apps may slow it down.",
      "hide": "Hide"
    },
    "panel": {
      "title_one": "Installing {{count}} local model",
      "title_other": "Installing {{count}} local models",
      "finished": "Local model installs",
      "paused": "paused",
      "done": "{{name}} is installed and can be selected."
    }
  },
  "layout": {
    "workspace": "Projects",
    "workspaceRail": "Projects",
    "workspaceTip": { "title": "Meet Projects", "text": "Organize projects, work in directories and connect IM chats in one place." },
    "workspaceGate": { "title": "Enable Projects", "text": "Enable the Projects power-up to use projects, workdirs and IM chats.", "enable": "Enable Projects", "error": "Could not enable Projects. Please try again." },
    "projects": "Projects",
    "projectsWaiting": "Claude is waiting on you",
    "slogan": "Your Intelligence, Orchestrated.",
    "version": "version<br/>{{version}}",
    "settings": "Settings",
    "nav": {
      "home": "AI Gateway",
      "gatewayRail": "Gateway",
      "railAgent": "Agent",
      "workspaceGroup": "Workspace",
      "settings": "Settings",
      "useOpenAI": "OpenAI SDK",
      "useAnthropic": "Anthropic SDK",
      "useCodex": "Codex",
      "useClaudeCode": "Claude Code",
      "useClaudeDesktop": "Claude Desktop",
      "useOpenCode": "OpenCode",
      "useAmp": "Amp",
      "usePi": "Pi",
      "useWorkBuddy": "WorkBuddy",
      "useDsh": "DeepSeek",
      "useXcode": "Xcode",
      "useVSCode": "VS Code",
      "useCursor": "Cursor",
      "useEmbed": "Embedding",
      "useDecisions": "Decisions",
      "useImageGen": "Image API",
      "useTeam": "Team",
      "useCustom": "Custom",
      "apiKeys": "API Keys",
      "oauth": "OAuth",
      "credential": "Credential",
      "prompt": "Prompt"
    },
    "sidebar": {
      "fold": "Fold {{name}}",
      "unfold": "Unfold {{name}}",
      "pinToTop": "Pin to top",
      "unpin": "Unpin",
      "newProfile": "New Profile",
      "newTeam": "New Team",
      "profileName": "Profile name",
      "profileHowTooltip": "What is a profile?",
      "profileHowTitle": "Claude Code profiles",
      "profileHowLead": "Run Claude Code with other models next to Default, e.g. a low-cost model for routine work and Claude for hard tasks. Default stays as it is.",
      "profileHowStep1": "Create one with New profile, or duplicate Default to start from its models.",
      "profileHowStep2": "Choose its models in the profile's Model Rules.",
      "profileHowStep3": "Start it from a terminal:",
      "profileHowStep3b": "or pick it for a Projects thread or a bot's chats.",
      "profileHowNote": "Your ~/.claude/settings.json is not changed; each profile has its own settings file.",
      "createTeamTooltip": "Create an isolated Team workspace",
      "sloganTooltip": "For all Solo Builders, Dev Teams and Agents.",
      "collapse": "Collapse sidebar",
      "doneEditing": "Done",
      "expand": "Expand sidebar"
    },
    // One-time callouts pointing at a control (components/CoachMark).
    "featureSwitch": { "disable": "Turn off {{name}}", "disabledTitle": "{{name}} is off", "disabledText": "You can turn it back on in Preferences → Power-ups." },
    "coachMarks": {
      "gotIt": "Got it",
      "agentVisibility": {
        "title": "Choose which agents show",
        "text": "Click the eye to show or hide agents in this list. Hidden ones stay here, one click away."
      },
      "powerUps": {
        "title": "Power-ups moved here",
        "text": "VModel, Projects, Guardrails and the other optional items are now switched on and off from this menu, under Power-ups."
      }
    },
    "activityBar": {
      "disconnected": "Disconnected",
      "offline": "Offline",
      "error": "Error",
      "theme": "Theme",
      "light": "Light",
      "dark": "Dark",
      "system": "System",
      "claude": "Claude",
      "ds": "DeepSeek",
      "click": "Click",
      "feedback": "Feedback",
      "preferences": "Preferences",
      "allSettings": "All settings"
    },
    "themeMenu": {
      "switchTo": "Switch to:",
      "theme": "Theme:"
    },
    "easterEgg": "Hi, I'm Tingly-Box, Your Smart AI Orchestrator",
    "githubStar": {
      "text": "Enjoying Tingly-Box? A star on GitHub helps others find it.",
      "cta": "Star on GitHub",
      "short": "Star"
    },
    "dashboard": "Dashboard",
    // Rail-level label only — the sidebar rows and the Team page's own
    // title keep using nav.useTeam ("Team", untranslated everywhere).
    "team": "Team",
    "usage": "Usage",
    "experimentalBadge": "Experimental",
    "bench": "Bench",
    "dashboardOverview": "Overview",
    "allTeams": "All teams",
    "userUsage": "Team usage",
    "quotaHistory": "Quota history",
    "heatmap": "Heatmap",
    "today": "Today",
    "yesterday": "Yesterday",
    "days": "Days",
    "remote": "IM",
    "image": "Image",
    "imageRail": "Image",
    "remoteControl": "Remote Control",
    "notify": "IM Notify",
    "imBots": "IM Bots",
    "bots": "Bots",
    "overview": "Overview",
    "platforms": {
      "weixin": "Weixin",
      "wecom": "WeCom",
      "telegram": "Telegram",
      "feishu": "Feishu",
      "lark": "Lark",
      "dingtalk": "DingTalk"
    },
    "guardrails": "Guardrails",
    "policyGroups": "Policy Groups",
    "policies": "Policies",
    "guardrailsHistory": "History",
    "mcp": "MCP",
    "sources": "Sources",
    "credentials": "Credentials",
    "credentialsAiKeys": "AI keys",
    "credentialsSystem": "System",
    "credentialsTools": "Tools",
    "virtualModels": "Virtual Models",
    "virtualModelsNavLabel": "VModel",
    "virtualModelsTooltip": "Built-in synthetic model providers for onboarding, demos, and dry-runs. They respond locally without contacting any upstream.",
    "accessControl": "Access Control",
    "status": "Status",
    "system": "System",
    "general": "General",
    "experimental": "Experimental",
    "develop": "Develop",
    "logs": "Logs",
    "skills": "Skills",
    "addProfile": "New profile",
    "addTeam": "Add Team",
    "teamKeys": "Team Keys",
    "teamKeysTooltip": "The keys of every Team on one page, grouped by Team.",
    "default": "default",
    "help": "Tips & Help",
    "helpShort": "Help",
    "powerUps": "Power-ups",
    "tools": "Tools",
    "servertool": "Servertool",
  },
  "system": {
    "pageTitle": "Server Status",
    "status": {
      "running": "Running",
      "stopped": "Stopped",
      "server": "Server",
      "keys": "Keys",
      "connected": "Connected",
      "uptime": "Uptime",
      "lastUpdated": "Last Updated: {{time}}",
      "loading": "Loading...",
      "unavailable": "Unavailable"
    },
    "notifications": {
      "startSuccess": "{{message}}",
      "stopSuccess": "{{message}}",
      "restartSuccess": "{{message}}",
      "startFailed": "{{error}}",
      "stopFailed": "{{error}}",
      "restartFailed": "{{error}}",
      "tokenGenerated": "Token generated successfully",
      "tokenGenerateFailed": "{{error}}"
    },
    "proxy": {
      "title": "Proxy Settings",
      "label": "Proxy",
      "respectEnvProxy": {
        "label": "Respect Environment Proxy",
        "helper": "When enabled, providers without explicit proxy configuration will use system proxy settings (HTTP_PROXY, HTTPS_PROXY, macOS system proxy, Clash, etc.)"
      },
      "globalProxyUrl": {
        "label": "Quick Proxy",
        "description": "Save a proxy you reuse often so providers and OAuth can pick it up with one click — per-provider proxy still wins if set.",
        "helper": "Reusable across providers and OAuth. Per-provider proxy takes priority.",
        "saveSuccess": "Quick proxy saved",
        "saveFailed": "Failed to save quick proxy"
      },
      "notifications": {
        "updateSuccess": "Proxy settings updated successfully",
        "updateFailed": "Failed to update proxy settings: {{error}}"
      }
    },
    "accessControl": {
      "userToken": "User Token (Control Panel)",
      "modelToken": "Model Token (API Proxy)",
      "copy": "Copy",
      "copied": "Copied!",
      "resetToken": "Reset Token",
      "resetting": "Resetting...",
      "secure": "Token is secure (randomly generated)",
      "warning": {
        "default": "You are using the default user token. This is a security risk! Please reset to a secure random token.",
        "resetNow": "Reset Now"
      },
      "reset": {
        "title": "Reset User Token",
        "confirm": "Are you sure you want to reset your user token?",
        "points": {
          "new": "A new random token will be generated",
          "session": "Your current session will be updated automatically",
          "other": "Any other browsers/devices will need to log in again",
          "stop": "The old token will immediately stop working"
        },
        "warning": "Make sure you have access to this device before resetting.",
        "cancel": "Cancel"
      },
      "success": {
        "title": "Token Reset Successfully",
        "message": "Your new user token has been generated and saved to your session.",
        "saved": "I've Saved My Token"
      }
    },
    "language": {
      "title": "Language",
      "description": "Select interface display language",
      "en": "English",
      "zh": "中文",
      "ru": "Русский",
      "current": "Current",
      "saveSuccess": "Language settings updated",
      "saveFailed": "Failed to update language settings"
    },
    "experimentalFeatures": {
      "projects": "Projects",
      "enableProjects": "Use Claude Code from the web and your IM chats: run it in a folder you choose, or hand a project its work and a coordinator runs each task as a thread in its own git worktree.",
      "projectsEnabledInfo": "Anyone who can sign in to this tingly-box, or who may use Remote Control through one of its bots, can now run Claude Code on this machine, in the folders and repositories they choose, and approve the tool calls it makes.",
      "remoteHosts": "Remote · Projects",
      "enableRemoteHosts": "Browse projects and threads on another machine whose tingly-box you reach over SSH. Read-only; replies and approvals happen on that machine.",
      "teamRemoteHosts": "Remote · Team",
      "enableTeamRemoteHosts": "Manage the Teams of another machine's tingly-box, reached over SSH: their rules and Team Keys, from this box's Team section. That machine's providers stay read-only.",
      "enableInfer": "Run open models on this computer: turning it on adds tingly-infer-llama to Model Select, where you install a model and pick it like any other.",
      "title": "Experimental Features",
      "description": "These experimental features apply globally to all scenarios. Individual scenarios can override these settings.",
      "gearNote": "The same switches as the gear menu at the bottom left (Preferences → Power-ups). A switch in either place changes both.",
      "skills": "Skills",
      "guardrails": "Guardrails",
      "enableIdeSkills": "Manage code snippets and skills from your IDE",
      "enableGuardrails": "Block risky tool calls and filter sensitive outputs",
      "on": "On",
      "off": "Off",
      "enabled": "enabled",
      "disabled": "disabled - Click to enable",
      "guardrailsEnabledInfo": "Guardrails is enabled. A \"Guardrails\" page is available in the sidebar for rule management.",
      "requiredMessage": "{{feature}} is off. Turn it on below to continue.",
      "enableFailed": "Could not enable this feature. Check the server connection and try again."
    },
    "about": {
      "title": "About",
      "version": "Version",
      "license": "License",
      "github": "GitHub",
      "available": "available",
      "copyVersion": "Copy version",
      "versionCopied": "Version copied to clipboard",
      "checkUpdate": "Click to check for updates",
      "updateAvailable": "Version {{version}} available — click to view"
    },
    "serverStatus": {
      "title": "Server Status",
      "server": "Server",
      "forceLogout": "Force logout",
      "refreshStatus": "Refresh status"
    },
    "preferences": {
      "title": "Appearance & Language",
      "themePalette": "Palette preview"
    }
  },
  "help": {
    "title": "Tips & Help",
    "description": "A few easy-to-miss but useful things.",
    "feedback": {
      "description": "Report a problem or share an idea on GitHub.",
      "action": "Open GitHub Issues"
    },
    "shortcut": {
      "title": "Desktop Shortcut",
      "description": "One click to restart Tingly Box and open the web UI. Never auto-updates or auto-restarts on its own — creating it is the only thing this does.",
      "create": "Create Shortcut",
      "recreate": "Recreate",
      "creating": "Creating...",
      "alreadyCreated": "Already created",
      "doubleClick": "Double-click it to start Tingly Box and open the web UI.",
      "runHeadless": "No graphical session on this machine? Run this instead:",
      "createFailed": "Failed to create shortcut: {{error}}"
    },
    "providers": {
      "title": "Provider Catalog",
      "description": "Browse the catalog or paste a config snippet — we'll figure out the rest."
    },
    "routing": {
      "title": "Routing & Tier Guides",
      "description": "Revisit how direct routing, smart routing, and model tiers work — the same diagrams and steps used elsewhere in the product.",
      "direct": "Direct Routing Guide",
      "smart": "Smart Routing Guide",
      "tier": "Tier Guide"
    },
    "team": {
      "title": "Team Guide",
      "description": "What a Team is for, how it's isolated, and how to configure a Team Key — the same guide available on any Team page.",
      "action": "How Team works"
    }
  },
  "update": {
    "download": "Download",
    "close": "Close",
    "checking": "Checking for updates...",
    "message": "A new version is available on GitHub. Would you like to download it now?",
    "later": "Later",
    "check": "Check for Updates",
    "checkUpdates": "Manual Update Check",
    "upToDate": "You're on the latest version",
    "updateAvailable": "New version available",
    "currentVersion": "Current version: {{version}}",
    "versionComparison": "{{latest}} is available (you have {{current}})",
    "releaseNotes": "View Release Notes",
    "updateMethods": "Update Methods",
    "copy": "Copy",
    "copied": "Copied!",
    "error": "Failed to check for updates",
    "methods": {
      "npx": {
        "title": "Quick Update (npx)",
        "description": "One command: downloads the new version and restarts the server"
      },
      "npm": {
        "title": "Global Install (npm)",
        "description": "Update the installed CLI, then restart the server to apply",
        "aliasNote": "tb is short for tingly-box; `tingly-box restart` works too"
      },
      "docker": {
        "title": "Docker Image",
        "description": "Pull from GitHub Container Registry"
      }
    }
  },
  "appError": {
    "title": "This page could not load",
    "updated": "Tingly Box was updated while this tab was open. Reload to use the new version.",
    "text": "Something went wrong while showing this page.",
    "reload": "Reload"
  },
  "health": {
    "connected": "Connected",
    "disconnected": "Disconnected",
    "checking": "Checking...",
    "lastChecked": "Last checked: {{time}}",
    "never": "Never",
    "retry": "Retry",
    "disconnectMessage": "Connection to server lost. Please check if the server is running.",
    "disconnectTitle": "Connection Lost"
  },
  "login": {
    "title": "Tingly Box",
    "subtitle": "Your Intelligence, Orchestrated",
    "tokenLabel": "Authentication Token",
    "tokenHelper": "Enter your user authentication token for UI and management access",
    "loginButton": "Login",
    "validating": "Validating...",
    "errors": {
      "invalidToken": "Invalid token. Please check your token and try again.",
      "validationFailed": "Failed to validate token. Please check your connection and try again.",
      "enterValidToken": "Please enter a valid token"
    },
  },
  "home": {
    "tabs": {
      "useOpenAI": "Use OpenAI",
      "useAnthropic": "Use Anthropic",
      "useClaudeCode": "Use Claude Code"
    },
    "emptyState": {
      "title": "No API Keys Available",
      "description": "Get started by adding your first AI API Key to use the service.",
      "button": "Connect Your First AI"
    },
    "token": {
      "generated": "{{label}} copied to clipboard!",
      "copyFailed": "Failed to copy to clipboard",
      "refresh": {
        "title": "Confirm Token Refresh",
        "alert": "Important Reminder",
        "description": "Modifying the token will cause configured tools to become unavailable. Are you sure you want to continue generating a new token?",
        "button": "Confirm Refresh"
      }
    },
  },
  "onboarding": {
    "title": "Welcome to Tingly Box",
    "subtitle": "Add your first AI provider to get started. Browse the catalog, or use Paste & detect with a config snippet — we’ll figure out the rest.",
    "hint": "Detection runs locally in the box; pasted text is not sent to any third party.",
    "browse": {
      "empty": "No providers match your search.",
      "selectProvider": "Select this provider",
      "section": {
        "global": "Global",
        "custom": "Custom"
      }
    },
    "paste": {
      "detectButton": "Detect",
      "manualFill": "Fill in manually",
      "noMatch": "No URL or API key detected. You can fill in the form manually.",
      "pickHint": "Pick the URL and the token you want to use, then click \"Use selected\".",
      "urlsTitle": "Detected URLs",
      "tokensTitle": "Detected tokens",
      "noURL": "No URLs detected.",
      "noToken": "No tokens detected.",
      "useSelected": "Use selected"
    },
    "quickLinks": "Quick Links",
    "goToDashboard": "Dashboard",
    "goToHelp": "Help & Docs",
    "dialog": {
      "goToAgents": "Go to AI Gateway",
      "message": "Your AI provider has been added successfully. Would you like to go to AI Gateway to start using it?",
      "stay": "Stay Here",
      "title": "Provider Added"
    },
    "success": "Provider added successfully! You can now create scenarios."
  },
  "serverInfo": {
    "title": "API Endpoints",
    "openAI": {
      "label": "OpenAI Base URL",
      "copyTooltip": "Copy OpenAI Base URL",
    },
    "anthropic": {
      "label": "Anthropic Base URL",
      "copyTooltip": "Copy Anthropic Base URL",
    },
    "docker": {
      "tooltip": "Docker mode. To access from container, configure network: --network=host on Linux, or use host.docker.internal on Docker Desktop (Mac/Windows)"
    },
    "authentication": {
      "title": "Authentication",
      "apiKeyLabel": "API Key",
    },
    "notifications": {
      "copied": "{{label}} copied to clipboard!",
      "copyFailed": "Failed to copy to clipboard",
    }
  },
  "hub": {
    "title": "Tingly Box",
    "status": {
      "healthy": "Running",
      "unhealthy": "Disconnected",
      "updateAvailable": "Update available"
    },
    "quota": {
      "title": "Provider Quota",
      "empty": "No quota data yet",
      "refresh": "Refresh quota",
      "sort": {
        "label": "Sort providers",
        "remaining": "Closest to limit",
        "name": "Name",
        "type": "Type"
      }
    }
  }
};

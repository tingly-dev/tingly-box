// Providers, credentials and access: provider dialogs, API keys, sharing keys, teams, access control
export default {
  "oauthProxyPrompt": {
    "title": "Does this sign-in need a proxy?",
    "body": "If the provider is not reachable directly from this machine, set a proxy now. Otherwise sign-in may time out and you would have to start over.",
    "useQuick": "Use quick proxy ({{url}})",
    "useProxy": "Use proxy & continue",
    "skip": "Continue without proxy"
  },
  "qoderConnection": {
    "scope": "This third-party connection uses Qoder client interfaces. Models, credits and permitted clients are determined by Qoder. A successful sign-in does not guarantee access from every client; use the connection within your account permissions and Qoder’s terms."
  },
  "workbuddyConnection": {
    "cardSummary": "Everyday work · Routing & tools",
    "proxyHint": "Optional: configure a network proxy for this connection.",
      "cnDescription": "Connect your WorkBuddy / CodeBuddy CN account for everyday work with Tingly Box routing and tool extensions.",
      "globalDescription": "Connect your WorkBuddy international account for everyday work with Tingly Box routing and tool extensions.",
      "scope": "This third-party connection uses WorkBuddy client interfaces. Models, credits and permitted clients are determined by WorkBuddy. A successful sign-in does not guarantee access from every client; use the connection within your account permissions and WorkBuddy’s terms."
  },
  "provider": {
    "pageTitle": "Credentials",
    "addButton": "Connect AI",
    "notifications": {
      "loadFailed": "Failed to load providers: {{error}}",
      "added": "Provider added successfully!",
      "updated": "Provider updated successfully!",
      "deleted": "Provider deleted successfully!",
      "addFailed": "Failed to add provider: {{error}}",
      "updateFailed": "Failed to update provider: {{error}}",
      "deleteFailed": "Failed to delete provider: {{error}}",
      "toggleFailed": "Failed to toggle provider: {{error}}",
    }
  },
  "cloudDialog": {
    "name": "Name",
    "connect": "Connect",
    "connected": "Provider connected successfully!",
    "connectFailed": "Failed to connect provider",
    "showAdvanced": "Advanced (optional)",
    "hideAdvanced": "Hide advanced",
    "awsAuthHint": "Authenticate with an Access Key ID + Secret pair, or a Bedrock API Key alone.",
    "validation": {
      "awsEitherOr": "Provide either Access Key ID + Secret Access Key, or a Bedrock API Key",
      "badRegion": "Region must look like \"us-east-1\" (lowercase letters, digits, hyphens)",
      "badLocation": "Location must look like \"us-east5\" or \"global\" (lowercase letters, digits, hyphens)",
      "badSaJson": "Service Account JSON is not valid JSON — paste the full key file content",
      "badEndpoint": "Endpoint must be a full URL like https://my-resource.openai.azure.com"
    },
    "fields": {
      "region": {"label": "Region"},
      "access_key_id": {"label": "Access Key ID"},
      "secret_access_key": {"label": "Secret Access Key"},
      "bearer_token": {"label": "Bedrock API Key", "helper": "Alternative to the access key pair — provide one or the other"},
      "session_token": {"label": "Session Token", "helper": "Optional — for temporary (STS) credentials"},
      "project_id": {"label": "Project ID"},
      "location": {"label": "Location"},
      "service_account_json": {"label": "Service Account JSON"},
      "endpoint": {"label": "Endpoint"},
      "api_version": {"label": "API Version"},
      "api_key": {"label": "API Key"}
    }
  },
  "providerDialog": {
    "editUx": {
      "proxySettings": "Proxy",
      "keyOptionalHint": "Optional for self-hosted services without authentication. Leave blank if no key is required.",
      "keyEditHint": "The current key is shown masked — click the eye to reveal it, type to replace. Select “No API key required” for a service without authentication.",
      "oauthStyleLocked": "API style is managed by OAuth and cannot be changed here.",
      "authentication": "Authentication",
      "googleCompatible": "Google Compatible",
      "googleHint": "For clients using the native Google API",
      "nameHint": "Shown in credentials and routing rules. Leave blank to use an automatic name.",
      "oauthNameRequired": "Enter a provider name.",
      "apiStyle": "API style",
      "providerType": "Provider type",
      "userId": "User ID",
      "accessToken": "Access token",
      "refreshToken": "Refresh token",
      "expiresAt": "Expires at",
      "expired": "Expired",
      "readonly": "Credentials managed automatically",
      "extraData": "Additional sign-in data",
      "description": "Update this provider’s name, credentials and endpoints.",
      "status": "Provider status",
      "activeHint": "Available to routing rules.",
      "inactiveHint": "Excluded from routing until enabled.",
      "testNeedsKey": "An API key is needed for this test. You can save without testing.",
      "keyRequired": "Enter an API key or select “No API key required”.",
      "urlError": "Enable at least one protocol and enter a valid HTTP or HTTPS URL for each enabled protocol.",
      "saveFailed": "Could not save changes. Please try again.",
      "proxyHint": "Optional proxy settings",
      "testConnection": "Test Connection",
      "stopTest": "Stop Test",
      "saving": "Saving…",
      "noKey": "No API key required",
      "showKey": "Show key",
      "hideKey": "Hide key",
      "openAIUrl": "OpenAI Base URL",
      "anthropicUrl": "Anthropic Base URL",
      "oauthTitle": "Edit OAuth Provider",
      "oauthDetails": "Sign-in details",
      "oauthHint": "Account information and automatically managed credentials"
    },
    "addTitle": "Connect AI",
    "editTitle": "Edit AI Config",
    "addButton": "Connect",
    "protocol": {
      "label": "Protocols",
      "openAILabel": "OpenAI Compatible",
      "anthropicLabel": "Anthropic Compatible",
      "helperOpenAI": "Supports models from OpenAI, Google and many other OpenAI-compatible providers",
      "helperAnthropic": "For Anthropic-compatible AI providers, commonly used with Claude Code",
      "fromTemplate": "from template",
      "recommendedBadge": "Recommended"
    },
    "candidates": {
      "title": "Matching providers — click to fill URLs"
    },
    "keyName": {
      "label": "Name",
      "placeholder": "e.g., OpenAI",
      "default": "Default Provider",
      "helper": "Leave blank to use the auto-generated name. You can rename later.",
      "editAction": "Edit name",
      "fallback": "Custom Provider"
    },
    "providerOrUrl": {
      "label": "Provider or Custom Base URL",
      "placeholder": "Select a provider or enter custom URL"
    },
    "apiKey": {
      "label": "API Key",
      "placeholderAdd": "Your API key",
      "placeholderEdit": "Type to replace the saved key",
    },
    "enabled": "Enabled",
    "export": {
      "action": "Copy Export",
      "copying": "Copying...",
      "base64": "Copy Base64",
      "jsonl": "Copy JSONL"
    },
    "advanced": {
      "title": "Advanced",
      "proxyUrl": {
        "label": "HTTP/SOCKS Proxy URL (Optional)",
        "placeholder": "http://127.0.0.1:7890 or socks5://127.0.0.1:7890",
        "helper": "Optional: Use a proxy to bypass region restrictions. Saved for future use.",
        "useGlobal": "Use quick proxy ({{url}})",
        "useGlobalNotSet": "Use quick proxy (not configured — set in System Settings)",
        "applyGlobal": "Apply quick proxy ({{url}})",
        "applyGlobalApplied": "Quick proxy applied"
      }
    },
    "verification": {
      "verifying": "Verifying...",
      "verifyButton": "Verify",
      "missingFields": "Please fill in all required fields (API Style, Name, API Base URL, API Key)",
      "failed": "Connection check failed",
      "networkError": "Unable to connect. Please check your network and proxy settings.",
      "cancelled": "Connection test cancelled",
      "timedOut": "Connection test timed out (30s) and was stopped",
      "responseTime": "Response time: {{time}}ms",
    },
    "forceAdd": {
      "title": "Add Provider Anyway?",
      "providerInfo": "Please confirm your provider configuration:",
      "message": "The connection check failed. This could be due to network issues, incorrect API key, or the provider not supporting standard verification methods.",
      "explanation": "Some providers may not pass standard checks but still work correctly.",
      "errorDetails": "Error details",
      "noKey": "Not provided",
      "cancel": "Go Back",
      "confirm": "Confirm to Add"
    },
    "provider": {
      "placeholder": "Base URL"
    },
    "v1Hint": {
      "apply": "Append /v1",
      "message": "Most OpenAI-compatible APIs need a /v1 suffix."
    }
  },
  "providerTable": {
    "quota": {
      "refreshAction": "Refresh quota",
      "used": "{{value}} used",
      "balance": "Balance",
      "leftOf": "{{value}} left of {{limit}}",
      "cost": "Cost",
      "readFailed": "Couldn't read quota",
      "retryAt": "Next automatic retry at {{time}}",
      "noLimits": "No quota limits reported",
      "none": "No quota reading yet",
      "refresh": "Refresh",
      "rawResponse": "Details",
      "redeem": {
        "use": "Use",
        "checkin": "Check in",
        "checkedIn": "Checked in",
        "title": "Use \"{{label}}\"?",
        "weekly": "It refills your weekly and 5-hour limits right now, and the next weekly cycle counts from today. This can't be undone.",
        "fiveHour": "It refills your 5-hour limit right now. This can't be undone.",
        "other": "It resets your quota right now. This can't be undone.",
        "confirm": "Use card",
        "confirming": "Using…",
        "spent": "Reset card used",
        "rejected": "Not used: {{message}}",
        "unconfirmed": "Couldn't confirm whether the card was used. It won't be retried — check the quota.",
        "notFound": "That card is no longer available",
        "busy": "Another card is being used for this provider",
        "error": "Couldn't use the card"
      }
    },
    "columns": {
      "name": "Name",
      "apiKey": "API Key",
      "apiBase": "API Base",
      "apiStyle": "API Style",
      "actions": "Actions",
      "status": "Status"
    },
    "status": {
      "enabled": "Enabled",
      "disabled": "Disabled"
    },
    "token": {
      "notSet": "Not set",
      "view": "View Token",
    },
    "deleteModal": {
      "title": "Delete Provider",
      "description": "Are you sure you want to delete provider \"{{name}}\"? This action cannot be undone.",
    },
    "tokenModal": {
      "title": "API Key - {{providerName}}",
      "loading": "Loading API key...",
      "copyButton": "Copy Token",
    }
  },
  "credentialPage": {
    "quotaLabel": "Quota",
    "modelsLabel": "Models",
    "sortBy": "Sort by",
    "sortName": "Name",
    "sortProvider": "Provider",
    "tableView": "Table view",
    "endpoint": "Endpoint",
    "twoEndpoints": "2 endpoints",
    "viewMode": "View mode",
    "listView": "List view",
    "cardView": "Card view",
    "status": "Status",
    "expiresAt": "Expires at",
    "baseUrl": "API base URL",
    "never": "Never",
    "expired": "Expired",
    "empty": "No credentials yet",
    "managing_one": "Managing {{count}} credential",
    "managing_other": "Managing {{count}} credentials",
    "emptyTitle": "Connect your first AI",
    "emptyDescription": "Sign in with a subscription you already have (Claude Code, Codex…) or paste an API key (OpenAI, Anthropic, DeepSeek…). Every credential lands here, and routing rules pick models from them.",
    "sectionOAuth": "OAuth",
    "oauthProtocolDual": "Serves OpenAI and Anthropic clients natively, no translation needed",
    "oauthProtocolSingle": "Native to {{style}} clients; other protocols are converted on the fly",
    "sectionApiKeys": "API Keys",
    "fallbackProviderName": "this provider",
    "unknownError": "Unknown error",
    "loadFailed": "Failed to load providers: {{error}}",
    "deleted": "Provider deleted successfully!",
    "deleteFailed": "Failed to delete provider: {{error}}",
    "toggleFailed": "Failed to toggle provider: {{error}}",
    "proxySwitchLabel": "Proxy for {{name}}",
    "proxyOnHint": "Proxy on: {{url}}. Click to turn it off (this clears the URL).",
    "proxyOffHint": "No proxy. Click to turn one on.",
    "proxyEnabledToast": "Proxy on for {{name}}",
    "proxyDisabledToast": "Proxy off for {{name}}",
    "proxyToggleFailed": "Couldn't change the proxy for {{name}}: {{error}}",
    "proxyEnableTitle": "Turn on proxy for {{name}}",
    "proxyEnableConfirm": "Turn on",
    "proxyUrlInvalid": "Enter a URL like http://host:port, https://host:port or socks5://host:port.",
    "proxyFromGlobal": "Prefilled with the quick proxy from System Settings.",
    "proxyEnterUrl": "The proxy this credential should connect through.",
    "tokenRefreshed": "Token refreshed successfully!",
    "reauthorized": "Provider reauthorized successfully!",
    "reauthorizeUnknownIssuer": "Cannot reauthorize: provider issuer is unknown",
    "refreshFailedTitle": "Token refresh failed",
    "refreshFailedBody": "Refreshing the token for <1>{{name}}</1> didn't work. If the credential was revoked or has fully expired, a refresh can't recover it — reauthorize to sign in again. This overwrites the credential in place, keeping the same provider so your routing rules and model keys stay intact.",
    "dismiss": "Dismiss",
    "reauthorize": "Reauthorize"
  },
  "apiKeyModal": {
    "title": "API Key",
    "description": "Your authentication token:",
    "clickToCopy": "Click to copy token",
    "copyButton": "Copy Token"
  },
  "sharingKeys": {
    "permission": {
      "column": "Permission",
      "quotaRead": "Read quota",
      "quotaReadHint": "Allow this account to read the quota relay at /tingly/team/quota. Per account, off by default.",
      "unknownHint": "Granted by a newer version; not editable here.",
      "granted": "Permission granted",
      "revoked": "Permission revoked",
      "updateFailed": "Failed to update permission"
    },
    "phone": {
      "keyActions": "Actions for {{name}}"
    },
    "title": "Team Keys",
    "createToken": "Create Token",
    "createDialogTitle": "Create Team Key",
    "displayName": "Display Name",
    "displayNamePlaceholder": "e.g., Team Alpha Key",
    "displayNameHelper": "A descriptive name for this Team Key",
    "deleteToken": "Delete Token",
    "deleteConfirm": "Are you sure you want to delete the token \"{{name}}\"? This action cannot be undone.",
    "nameRequired": "Display Name is required",
    "createSuccess": "Token created successfully",
    "createFailed": "Failed to create token",
    "deleteSuccess": "Token deleted successfully",
    "deleteFailed": "Failed to delete token",
    "copiedToClipboard": "Token copied to clipboard",
    "copyFailed": "Failed to copy token",
    "revealFailed": "Could not read the key",
    "hostTooOld": "This host's tingly-box is too old to manage its keys from here; update it.",
    "disabled": "Token disabled",
    "enabled": "Token enabled",
    "updateFailed": "Failed to update token",
    "moveToken": "Move Key",
    "destinationTeam": "Destination team",
    "noDestinationTeam": "No other active team",
    "moveHelper": "Move {{name}} without rotating its key.",
    "moveSuccess": "Key moved to the new team",
    "moveFailed": "Failed to move key",
    "teamKeysTitle": "Team Keys",
    "allSubtitle": "The keys of every Team, grouped by Team — {{keys}} in total across {{teams}} Teams.",
    "openTeam": "Open Team",
    "emptyTeam": "No Team Keys in this Team yet.",
    "loadFailed": "Failed to load Team Keys",
    "createDisabledTeam": "This Team is disabled. Enable it before creating Team Keys.",
    "overview": {
      "count_one": "{{count}} key",
      "count_other": "{{count}} keys",
      "expand": "Show all keys",
      "collapse": "Hide keys",
      "empty": "No keys in this Team yet. Create one for each person you hand the Team to."
    },
    "table": {
      "name": "Name",
      "user": "User",
      "token": "Token",
      "status": "Status",
      "created": "Created",
      "lastUsed": "Last Used",
      "actions": "Actions",
      "empty": "No Team Keys yet. Create one to share model access with your team.",
      "hide": "Hide",
      "show": "Show",
      "copy": "Copy",
      "active": "Active",
      "inactive": "Disabled",
      "moveTooltip": "Move to another team",
      "limitsTooltip": "Limits for this person",
      "deleteTooltip": "Delete token"
    }
  },
  "teams": {
    "accessTitle": "Team Access",
    "keyScopeSummary": "Sharing keys for {{team}} ({{slug}}) work only with /tingly/team and /tingly/team/v1. They cannot access other Teams, scenario endpoints, or management APIs.",
    "allKeysScopeSummary": "Each Team Key works only for the Team it belongs to, via /tingly/team and /tingly/team/v1. Moving a key to another Team takes effect immediately, without rotating it.",
    "keyScopeInfoLabel": "Sharing key access scope",
    "editTeam": "Team settings",
    "name": "Team name",
    "inactive": "Inactive",
    "disabledHint": "This team is disabled. Its Team Keys cannot access model endpoints until the team is enabled.",
    "enableTeam": "Enable team",
    "disableTeam": "Disable team",
    "deleteTeam": "Delete team",
    "duplicateTeam": "Duplicate team",
    "duplicateTitle": "Duplicate Team",
    "duplicateDescription": "Creates a new team with the same model routing. Team Keys are not copied; the new team starts without any. {{team}} stays unchanged.",
    "duplicated": "Team duplicated",
    "duplicateFailed": "Failed to duplicate team",
    "remote": {
      "hostState": "{{host}} ({{state}}): this Team's page works again once the host is connected",
      "openHost": "Open host",
      "missing": "{{host}} no longer lists this Team. Remove it from the host's Teams, or check the host.",
      "baseUrlUnknown": "Members reach this Team at {{host}}'s own address, which this box does not know. Set it as the Team URL on the host page."
    },
    "deleteConfirm": "Delete {{team}} and its model routing? Move or delete all of its Team Keys first.",
    "loadFailed": "Failed to load teams",
    "saveFailed": "Failed to save team",
    "createSuccess": "Team created",
    "updateSuccess": "Team updated",
    "deleteSuccess": "Team deleted",
    "deleteFailed": "Team cannot be deleted while it owns Team Keys",
    "enabled": "Team enabled",
    "disabled": "Team disabled",
    "guide": {
      "trigger": "How Team works",
      "title": "How Team works",
      "subtitle": "Step {{current}} of {{total}}",
      "previous": "Previous",
      "next": "Next",
      "gotIt": "Got it!",
      "steps": {
        "usage": {
          "title": "What a Team is for",
          "content": "A Team is an isolated slice of this instance — its own rules, Team Keys, and usage, separate from your other scenarios and Teams.",
          "bullet1": "Give a group — a customer, a sub-team, an external app — model access without sharing your main setup.",
          "bullet2": "Add rules to this Team below, just like on any other scenario page."
        },
        "isolation": {
          "title": "How it's separated",
          "content": "A Team Key belongs to exactly one Team and can only reach /tingly/team[/v1].",
          "bullet1": "Moving or disabling a key or Team takes effect immediately.",
          "bullet2": "Your Global model token isn't Team-scoped — it still has full access."
        },
        "keys": {
          "title": "Configure a Team Key",
          "content": "Click \"Team Keys\" above to create one for this Team.",
          "bullet1": "Name it, then copy the tb-share-… value — shown only once.",
          "bullet2": "Move it to another Team anytime, without rotating it."
        },
        "principles": {
          "title": "How it's used",
          "content": "Point the client at this Team's Base URL, using its Team Key as the API key.",
          "bullet1": "Base URL and API key are shown in the Team Access panel above.",
          "bullet2": "Requests route through the rules below — only models added there are reachable."
        }
      }
    }
  },
  "accessControl": {
    "pageTitle": "Access Control",
    "pageDescription": "Manage your authentication tokens for control panel and API access.",
    "userToken": {
      "title": "User Token (Control Panel)",
      "description": "This token protects access to the web control panel. Keep it secure and don't share it with API users.",
      "resetToken": "Reset User Token",
      "resetTitle": "Reset User Token",
      "resetConfirm": "Are you sure you want to reset your user token?",
      "resetPoints": {
        "new": "A new random token will be generated",
        "session": "Your current session will be updated automatically",
        "other": "Any other browsers/devices will need to log in again",
        "stop": "The old token will immediately stop working"
      },
      "resetWarning": "Make sure you have access to this device before resetting.",
      "resetCancel": "Cancel",
      "resetConfirmButton": "Reset",
      "resetSuccess": "User Token Reset Successfully",
      "resetSuccessMessage": "Your new user token has been generated and saved to your session.",
      "saved": "I've Saved My Token",
      "pullToken": "Pull latest token from server"
    },
    "modelToken": {
      "title": "Model Token (API Proxy)",
      "description": "Share this token with users who need API access to LLM endpoints.",
      "sharing": "Share the Model Token (above) with users who need to access the LLM API. Keep the User Token private.",
      "resetToken": "Reset Model Token",
      "resetTitle": "Reset Model Token",
      "resetConfirm": "Are you sure you want to reset the model token?",
      "resetPoints": {
        "new": "A new random token will be generated",
        "stop": "The old token will immediately stop working - all API clients will need to update"
      },
      "resetWarning": "Make sure all API clients have been notified before resetting.",
      "resetCancel": "Cancel",
      "resetConfirmButton": "Reset",
      "resetSuccess": "Model Token Reset Successfully",
      "resetSuccessMessage": "Your new model token has been generated. Make sure to update your API clients.",
      "saved": "I've Updated My Clients",
      "pullToken": "Pull latest token from server"
    },
    "mcpToken": {
      "title": "MCP Token (MCP Profiles)",
      "description": "Give this token to agents (Claude Code, Codex, OpenCode) that connect to an MCP profile. It opens the MCP profile endpoints and nothing else.",
      "resetToken": "Reset MCP Token",
      "resetTitle": "Reset MCP Token",
      "resetConfirm": "Are you sure you want to reset the MCP token?",
      "resetPoints": {
        "new": "A new random token will be generated",
        "stop": "The old token will immediately stop working - every agent registered with it needs the new one"
      },
      "resetWarning": "Re-register the MCP profile in your agents after resetting.",
      "resetCancel": "Cancel",
      "resetConfirmButton": "Reset",
      "resetSuccess": "MCP Token Reset Successfully",
      "resetSuccessMessage": "Your new MCP token has been generated. Copy the registration command from the MCP profile page again.",
      "saved": "I've Updated My Agents"
    },
    "securityInfo": {
      "title": "Token Security",
      "description": "Understanding the difference between User Token and Model Token:",
      "point1": "User Token: Protects the web control panel and administrative functions",
      "point2": "Model Token: Used by API clients to access LLM endpoints (/openai/*, /anthropic/*, /tingly/*)",
      "point3": "Share Model Token with API users, but never share User Token"
    },
    "copy": "Copy",
    "copied": "Copied!",
    "resetting": "Resetting...",
    "viewFullToken": "View Full Token",
    "fullTokenWarning": "Keep your token secure. Anyone with this token can access your control panel.",
    "secure": "Token is secure (randomly generated)",
    "warning": {
      "default": "You are using the default user token. This is a security risk!",
      "description": "The default token is publicly known and should be replaced with a secure random token.",
      "resetNow": "Reset Now"
    },
    "success": {
      "title": "Token Reset Successfully",
      "message": "Your new user token has been generated and saved to your session. Make sure to save it securely.",
      "saved": "I've Saved My Token"
    }
  },
  "credentialsSection": {
    "system": {
      "title": "System",
      "subtitle": "Tokens and secrets Tingly Box issues to people, clients and agents",
      "emptyTitle": "No system credentials",
      "emptyDescription": "Tingly Box creates its access tokens on first start."
    },
    "tools": {
      "title": "Tools",
      "subtitle": "Keys your tools, bots and MCP servers use",
      "emptyTitle": "No tool credentials yet",
      "emptyDescription": "Keys appear here once web search, a bot or an MCP server is set up.",
      "setUpWebSearch": "Set up web search",
      "connectBot": "Connect a bot"
    },
    "count_one": "{{count}} credential",
    "count_other": "{{count}} credentials",
    "groups": {
      "access": "Access tokens",
      "sharing": "Sharing keys",
      "remote": "Remote hosts",
      "signing": "Signing secrets",
      "webtool": "Web search",
      "mcp": "MCP servers",
      "bot": "IM bots",
      "github": "Projects"
    },
    "columns": {
      "status": "Status",
      "name": "Name",
      "usedBy": "Used by",
      "value": "Value",
      "lastUsed": "Last used",
      "actions": "Actions"
    },
    "status": {
      "set": "Set",
      "unset": "Not set",
      "invalid": "Invalid"
    },
    "names": {
      "user_token": "User token",
      "model_token": "Model token",
      "mcp_token": "MCP token",
      "jwt_secret": "JWT secret",
      "api_token_secret": "Sharing-key signing secret",
      "sharing_key": "Sharing key",
      "github": "GitHub (gh login)",
      "mcp_oauth_secret": "OAuth client secret"
    },
    "usedBy": {
      "user_token": "Web UI login, control API",
      "model_token": "Gateway: agents, Claude Code, Projects",
      "mcp_token": "MCP clients",
      "jwt_secret": "Legacy token endpoint",
      "api_token_secret": "Sharing keys",
      "sharing_key": "Team access to the gateway",
      "remote_host": "Projects on {{name}}",
      "webtool_key": "Web Tool",
      "mcp_header": "MCP server {{name}}",
      "mcp_env": "MCP server {{name}}",
      "mcp_oauth_secret": "MCP server {{name}}",
      "bot_secret": "{{platform}} bot",
      "github": "Push, pull requests, issues"
    },
    "botFields": {
      "token": "Bot token",
      "clientId": "App ID",
      "clientSecret": "App secret"
    },
    "flags": {
      "token": "Token",
      "password": "password",
      "passphrase": "key passphrase"
    },
    "value": {
      "unset": "Not set",
      "set": "Set, never shown",
      "hidden": "Hidden, never shown",
      "github": "Signed in with gh",
      "flags": "{{flags}} set"
    },
    "lastUsedAt": "Used {{when}}",
    "actions": {
      "reveal": "Reveal",
      "copy": "Copy",
      "rotate": "Rotate",
      "edit": "Edit",
      "set": "Set",
      "test": "Test",
      "testing": "Testing…",
      "more": "More actions for {{name}}"
    },
    "openIn": {
      "access": "Open in Access control",
      "sharing": "Open in Team keys",
      "remote": "Open remote host",
      "mcp": "Open in MCP tools",
      "bot": "Open bot page"
    },
    "revealConfirm": {
      "title": "Reveal {{name}}?",
      "copyTitle": "Copy {{name}}?",
      "description": "The full value is sent to this browser once, and the reveal is recorded in the audit log."
    },
    "revealing": "Revealing…",
    "revealedNote": "Revealed just now · recorded in the audit log",
    "rotateConfirm": {
      "title": "Rotate {{name}}?",
      "body": "A new value is generated and shown once.",
      "usedBy": "Used by: {{usedBy}}",
      "stops": "Anything still using the old value stops working",
      "userToken": "This browser switches to the new token; other signed-in browsers are signed out",
      "audit": "The rotation is recorded in the audit log."
    },
    "rotating": "Rotating…",
    "rotated": {
      "title": "{{name}} rotated",
      "message": "This is the only time the full value is shown here. Save it where it is needed.",
      "saved": "I've saved it"
    },
    "test": {
      "ok": "Test passed ({{ms}} ms)",
      "connected": "Test passed",
      "failed": "Test failed: {{error}}"
    },
    "copied": "Copied",
    "copyFailed": "Could not copy",
    "close": "Close",
    "cancel": "Cancel",
    "loadFailed": "Could not load credentials",
    "revealFailed": "Could not reveal this credential",
    "rotateFailed": "Could not rotate this credential"
  }
};

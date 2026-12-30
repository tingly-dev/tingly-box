// The app's route table, kept out of App.tsx so it can be imported without
// rendering anything: routes.contract.test.ts walks it to check that every
// path another surface links to (Wails tray, legacy redirects) lands on a
// real page instead of falling through to the catch-all.
import { SHELL_ROUTES } from './shellRoutes';
import { lazy, type ComponentType } from 'react';
import { createRoutesFromElements, Navigate, Route, useLocation, type RouteObject } from 'react-router-dom';
import ProtectedRoute from './ProtectedRoute';
import ExperimentalFeatureGate, { RemoteHostGate } from './ExperimentalFeatureGate';
import Layout from '@/layout/Layout';
// Login is the only pre-auth screen — it's reachable before ProtectedRoute
// can even evaluate, so it stays eager. Everything else, HelpPage included,
// is a normal post-auth route and is lazy-loaded below.
import Login from '@/features/auth/Login';
import { createNavigationMemory } from './navigationMemory';
import { dashboardPage, projectsPages, projectsShell } from './routeChunks';

// Every route below this point is reached only after auth + navigation, so it
// is lazy-loaded: each becomes its own chunk that downloads on first visit
// instead of being bundled into the initial page load.
const HelpPage = lazy(() => import('@/features/help/HelpPage'));
const VirtualModelsPage = lazy(() => import('@/features/virtualModels/VirtualModelsPage'));
const UseOpenAIPage = lazy(() => import('@/features/scenario/UseOpenAIPage'));
const UseAnthropicPage = lazy(() => import('@/features/scenario/UseAnthropicPage'));
const UseCodexPage = lazy(() => import('@/features/scenario/UseCodexPage'));
const UseClaudeCodePage = lazy(() => import('@/features/scenario/UseClaudeCodePage'));
const ClaudeCodeProfilePage = lazy(() => import('@/features/scenario/ClaudeCodeProfilePage'));
const UseClaudeDesktopPage = lazy(() => import('@/features/scenario/UseClaudeDesktopPage'));
const UseVModelPage = lazy(() => import('@/features/scenario/UseVModelPage'));
const UseCustomPage = lazy(() => import('@/features/scenario/UseCustomPage'));
const UseTeamPage = lazy(() => import('@/features/scenario/UseTeamPage'));
const TeamKeysPage = lazy(() => import('@/features/scenario/TeamKeysPage'));
const AgentLanding = lazy(() => import('@/features/scenario/AgentLanding'));
const UseOpenCodePage = lazy(() => import('@/features/scenario/UseOpenCodePage'));
const UseAmpPage = lazy(() => import('@/features/scenario/UseAmpPage'));
const UsePiPage = lazy(() => import('@/features/scenario/UsePiPage'));
const UseWorkBuddyPage = lazy(() => import('@/features/scenario/UseWorkBuddyPage'));
const UseDshPage = lazy(() => import('@/features/scenario/UseDshPage'));
const UseXcodePage = lazy(() => import('@/features/scenario/UseXcodePage'));
const UseVSCodePage = lazy(() => import('@/features/scenario/UseVSCodePage'));
const UseCursorPage = lazy(() => import('@/features/scenario/UseCursorPage'));
const UseEmbedPage = lazy(() => import('@/features/scenario/UseEmbedPage'));
const UseDecisionsPage = lazy(() => import('@/features/scenario/UseDecisionsPage'));
const DesignPage = lazy(() => import('@/features/design/DesignPage'));
const DesignRenderPage = lazy(() => import('@/features/design/RenderPage'));
const ImageApiPage = lazy(() => import('@/features/image/ImageApiPage'));
const ImagePlaygroundPage = lazy(() => import('@/features/image/ImagePlaygroundPage'));
const ImageProfilePage = lazy(() => import('@/features/image/ImageProfilePage'));
const ImageLibraryPage = lazy(() => import('@/features/image/ImageLibraryPage'));
const ImageToPromptPage = lazy(() => import('@/features/image/ImageToPromptPage'));
const IdeaToPromptPage = lazy(() => import('@/features/image/IdeaToPromptPage'));
const CredentialPage = lazy(() => import('@/features/credential/CredentialPage'));
const SystemCredentialsPage = lazy(() => import('@/features/credential/SystemCredentialsPage'));
const ToolCredentialsPage = lazy(() => import('@/features/credential/ToolCredentialsPage'));
const System = lazy(() => import('@/features/system/System'));
const AccessControl = lazy(() => import('@/features/system/AccessControl'));
const LogsPage = lazy(() => import('@/features/logs/LogsPage'));
const ExperimentalPage = lazy(() => import('@/features/system/ExperimentalPage'));
const DevelopPage = lazy(() => import('@/features/system/DevelopPage'));
const SecurityGuardrailPage = lazy(() => import('@/features/guardrails/SecurityGuardrailPage'));
const DashboardPage = lazy(dashboardPage);
const UserUsagePage = lazy(() => import('@/features/dashboard/userUsage/UserUsagePage'));
const QuotaHistoryPage = lazy(() => import('@/features/dashboard/QuotaHistoryPage'));
const ModelTestPage = lazy(() => import('@/features/probe/ModelTestPage'));
const BenchPage = lazy(() => import('@/features/bench/BenchPage'));
const RetiredRecordingsPage = lazy(() => import('@/features/skills/RetiredRecordingsPage'));
const SkillPage = lazy(() => import('@/features/skills/SkillPage'));
const TelegramPage = lazy(() => import('@/features/bots/TelegramPage'));
const FeishuPage = lazy(() => import('@/features/bots/FeishuPage'));
const LarkPage = lazy(() => import('@/features/bots/LarkPage'));
const DingTalkPage = lazy(() => import('@/features/bots/DingTalkPage'));
const WeixinPage = lazy(() => import('@/features/bots/WeixinPage'));
const WeComPage = lazy(() => import('@/features/bots/WeComPage'));
const QQPage = lazy(() => import('@/features/bots/QQPage'));
const BotOverviewPage = lazy(() => import('@/features/bots/BotOverviewPage'));
// Projects' pages come from @tingly/projects; this wrapper gives them Tingly
// Box's fetch, routes and strings (.design/projects.md §3).
// A Projects page in the host's wiring: the shell and the page are fetched
// together, so neither waits for the other.
const projectsRoute = <P extends object>(load: () => Promise<{ default: ComponentType<P> }>, props: P) => lazy(async () => {
    const [{ default: Shell }, { default: Page }] = await Promise.all([projectsShell(), load()]);
    return { default: () => <Shell><Page {...props} /></Shell> };
});
const ProjectsHome = projectsRoute(projectsPages.home, {});
const ProjectsList = projectsRoute(projectsPages.list, {});
const ProjectsFolder = projectsRoute(projectsPages.folder, {});
const ProjectsProject = projectsRoute(projectsPages.project, {});
const RemoteHostPage = lazy(() => import('@/features/remoteHosts/RemoteHostPage'));
const MCPToolsPage = lazy(() => import('@/features/mcp/MCPToolsPage'));
const MCPProfilesPage = lazy(() => import('@/features/mcp/MCPProfilesPage'));
const HubPage = lazy(() => import('@/features/hub/HubPage'));
const MorePage = lazy(() => import('@/shell/MorePage'));

// LegacyBotsRedirect keeps old bookmarks working: the per-platform
// /remote-agent/:platform and /remote-control/* pages, and the original
// /remote-coder surface, are all gone — Remote Control settings now live on
// the bot overview, so they all land there (query string kept).
const LegacyBotsRedirect = () => {
    const location = useLocation();
    return <Navigate to={`/bots/overview${location.search}`} replace />;
};

// Guardrails used to be four sibling pages. They now live in one panel;
// bookmarks and deep links land there instead of 404ing (the query string is
// kept so ?policyId= still opens the editor).
const LegacyGuardrailsRedirect = () => {
    const location = useLocation();
    return <Navigate to={`/guardrails${location.search}`} replace />;
};

export const appRoutes: RouteObject[] = createRoutesFromElements(
    <>
        <Route path="/login" element={<Login />} />
        <Route path="/login/:token" element={<Login />} />
        {/* Opened only by the server's headless Chrome to draw linked pages; its
            Design session cookie is its only credential (features/design/RenderPage). */}
        <Route path="/design-render" element={<DesignRenderPage />} />
        {/* Resolve the landing before mounting the sidebar for the first time. */}
        <Route path="/" element={<ProtectedRoute><AgentLanding /></ProtectedRoute>} />
        {/* Protected routes with Layout */}
        <Route
            handle={{ remember: true }}
            element={
                <ProtectedRoute>
                    <Layout onLocationChange={location => navigationMemory.save(location)} />
                </ProtectedRoute>
            }
        >
            <Route path="/help" element={<HelpPage />} />
            {/* The phone shell's management entry; the desktop shell sends it to /agent. */}
            <Route path="/more" handle={{ remember: false }} element={<MorePage />} />
            <Route path="/bench" element={<BenchPage />} />
            {/* Back-compat: the old standalone Onboarding page was folded into
                Help — keep old bookmarks/links working. */}
            <Route path="/onboarding" element={<Navigate to="/help" replace />} />
            {/* Tray hub: compact landing page shown by the tray-mode window */}
            <Route path="/hub" handle={{ remember: false }} element={<HubPage />} />
            {/* Function panel routes */}
            <Route path="/agent" handle={{ remember: false }} element={<AgentLanding />} />
            <Route path="/agent/openai" element={<UseOpenAIPage />} />
            <Route path="/agent/anthropic" element={<UseAnthropicPage />} />
            <Route path="/agent/codex" element={<UseCodexPage />} />
            <Route path="/agent/claude_code" element={<UseClaudeCodePage />} />
            <Route path="/agent/claude_code/profile/:profileId" element={<ClaudeCodeProfilePage />} />
            <Route path="/agent/claude_desktop" element={<UseClaudeDesktopPage />} />
            <Route path="/agent/vmodel" element={<UseVModelPage />} />
            <Route path="/agent/custom" element={<UseCustomPage />} />
            {/* "agent" was renamed to "custom" (formerly OpenClaw); keep the old
                bookmarked path working. */}
            <Route path="/agent/agent" element={<Navigate to="/agent/custom" replace />} />
            <Route path="/agent/team" element={<UseTeamPage />} />
            <Route path="/agent/team/keys" element={<TeamKeysPage />} />
            <Route path="/agent/team/:teamSlug" element={<UseTeamPage />} />
            <Route path="/agent/opencode" element={<UseOpenCodePage />} />
            <Route path="/agent/amp" element={<UseAmpPage />} />
            <Route path="/agent/pi" element={<UsePiPage />} />
            <Route path="/agent/workbuddy" element={<UseWorkBuddyPage />} />
            <Route path="/agent/dsh" element={<UseDshPage />} />
            <Route path="/agent/xcode" element={<UseXcodePage />} />
            <Route path="/agent/vscode" element={<UseVSCodePage />} />
            <Route path="/agent/cursor" element={<UseCursorPage />} />
            <Route path="/agent/embed" element={<UseEmbedPage />} />
            <Route path="/agent/decisions" element={<UseDecisionsPage />} />
            <Route path="/design/new/blank" handle={{ remember: false }} element={<ExperimentalFeatureGate feature="design"><DesignPage view="new" /></ExperimentalFeatureGate>} />
            <Route path="/design/trash/list" element={<ExperimentalFeatureGate feature="design"><DesignPage view="trash" /></ExperimentalFeatureGate>} />
            <Route path="/design/:project?" element={<ExperimentalFeatureGate feature="design"><DesignPage /></ExperimentalFeatureGate>} />
            {/* Design keeps the drawing URLs; Gateway owns /image/api. Keep old /agent/* links. */}
            <Route path="/image" element={<Navigate to="/image/playground" replace />} />
            <Route path="/image/playground" element={<ImagePlaygroundPage />} />
            <Route path="/image/profile/:profileId" element={<ImageProfilePage />} />
            <Route path="/image/idea-to-prompt" element={<IdeaToPromptPage />} />
            <Route path="/image/to-prompt" element={<ImageToPromptPage />} />
            <Route path="/image/library" element={<ImageLibraryPage />} />
            <Route path="/image/api" element={<ImageApiPage />} />
            <Route path="/agent/image" element={<Navigate to="/image/api" replace />} />
            <Route path="/agent/playground" element={<Navigate to="/image/playground" replace />} />
            <Route path="/agent/imagegen" element={<Navigate to="/image/api" replace />} />
            {/* Credential routes - new unified page */}
            <Route path="/credentials" element={<CredentialPage />} />
            <Route path="/credentials/system" element={<SystemCredentialsPage />} />
            <Route path="/credentials/tools" element={<ToolCredentialsPage />} />
            {/* Virtual Models page - peer of Model Key and Sharing */}
            <Route path="/credentials/virtual-models" element={<VirtualModelsPage />} />
            {/* Other routes */}
            <Route path="/system" element={<System />} />
            <Route path="/access-control" element={<AccessControl />} />
            {/* The old Credentials > Sharing page; keys now live under Team (.design/team.md §9). */}
            <Route path="/tingly-box-token" element={<Navigate to="/agent/team/keys" replace />} />
            <Route path="/system/develop" element={<DevelopPage />} />
            <Route path="/system/experimental" element={<ExperimentalPage />} />
            {/* Dashboard routes with time range */}
            <Route path="/dashboard" element={<Navigate to="/dashboard/today" replace />} />
            {/* The Overview page was removed; keep its bookmarks working. */}
            <Route path="/dashboard/overview" element={<Navigate to="/dashboard/today" replace />} />
            <Route path={SHELL_ROUTES.logs} element={<LogsPage />} />
            <Route path="/dashboard/users/:teamId?" element={<UserUsagePage />} />
            <Route path="/dashboard/quota-history" element={<QuotaHistoryPage />} />
            <Route path="/dashboard/:timeRange" element={<DashboardPage />} />
            {/* Token Heatmap merged into the Usage Dashboard; keep old
                /overview links working by redirecting to the dashboard. */}
            <Route path="/overview" element={<Navigate to="/dashboard/7d" replace />} />
            <Route path="/overview/:timeRange" element={<Navigate to="/dashboard/7d" replace />} />
            <Route path="/model-test/:providerUuid" element={<ModelTestPage />} />
            {/* Prompt routes */}
            <Route path="/prompt/user" handle={{ remember: false }} element={<RetiredRecordingsPage />} />
            <Route path="/prompt/skill" element={<ExperimentalFeatureGate feature="skill_ide"><SkillPage /></ExperimentalFeatureGate>} />
            <Route path="/prompt/command" element={<Navigate to="/prompt/skill" replace />} />
            {/* Retired Remote Coder bookmarks now enter Remote Control. */}
            <Route path="/remote-coder" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            <Route path="/remote-coder/*" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            {/* Bots — Overview is the front door: every connected bot, across every
                platform, one list. The old per-platform pages stay live (not
                removed) as deep-link targets — /bots/:platform?add=1 links and any
                bookmarks into them keep working — but Overview is what's in the nav. */}
            <Route path="/bots" element={<Navigate to="/bots/overview" replace />} />
            <Route path="/bots/overview" element={<BotOverviewPage />} />
            <Route path="/bots/telegram" element={<TelegramPage />} />
            <Route path="/bots/feishu" element={<FeishuPage />} />
            <Route path="/bots/lark" element={<LarkPage />} />
            <Route path="/bots/dingtalk" element={<DingTalkPage />} />
            <Route path="/bots/weixin" element={<WeixinPage />} />
            <Route path="/bots/wecom" element={<WeComPage />} />
            <Route path="/bots/qq" element={<QQPage />} />
            {/* Legacy capability URLs land on the bot overview. */}
            <Route path="/notify" element={<Navigate to="/bots/overview" replace />} />
            {/* Projects — a coordinator running Claude Code threads; its own
                rail item (useActivityItems). */}
            <Route path="/workspace" element={<ExperimentalFeatureGate feature="projects"><ProjectsHome /></ExperimentalFeatureGate>} />
            <Route path="/projects" element={<ExperimentalFeatureGate feature="projects"><ProjectsList /></ExperimentalFeatureGate>} />
            <Route path="/projects/folder" handle={{ restoreParams: ['path', 'group', 'session'], requiredParam: 'path' }} element={<ExperimentalFeatureGate feature="projects"><ProjectsFolder /></ExperimentalFeatureGate>} />
            {/* Bind moved onto the bot page: each bot lists its chats and binds them there. */}
            <Route path="/projects/im" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            <Route path="/projects/:id" handle={{ restoreParams: ['thread'] }} element={<ExperimentalFeatureGate feature="projects"><ProjectsProject /></ExperimentalFeatureGate>} />
            {/* Remote hosts: a remote tingly-box reached over SSH. Its projects
                open in the ordinary /projects/<host>~<id> pages
                (.design/remote-hosts.md D14); this is the host's own page.
                Part of Workspace; it also opens with only Team's remote
                switch on (.design/team-remote-hosts.md G9). */}
            <Route path="/remote-hosts/:hostId" element={<RemoteHostGate><RemoteHostPage /></RemoteHostGate>} />
            {/* Legacy Remote Control URL. */}
            <Route path="/remote-agent" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            {/* Back-compat: per-platform pages and the pre-split /remote-control/* */}
            <Route path="/remote-agent/:platform" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            <Route path="/remote-control/*" handle={{ remember: false }} element={<LegacyBotsRedirect />} />
            {/* Guardrails: one page. The old pages redirect into it. */}
            <Route path="/guardrails" element={<ExperimentalFeatureGate feature="guardrails"><SecurityGuardrailPage /></ExperimentalFeatureGate>} />
            <Route path="/guardrails/groups" element={<ExperimentalFeatureGate feature="guardrails"><LegacyGuardrailsRedirect /></ExperimentalFeatureGate>} />
            <Route path="/guardrails/rules" element={<ExperimentalFeatureGate feature="guardrails"><LegacyGuardrailsRedirect /></ExperimentalFeatureGate>} />
            <Route path="/guardrails/history" element={<ExperimentalFeatureGate feature="guardrails"><LegacyGuardrailsRedirect /></ExperimentalFeatureGate>} />
            {/* MCP Settings */}
            <Route path="/mcp/tools" element={<MCPToolsPage />} />
            <Route path="/mcp/profile/:profileId" element={<MCPProfilesPage />} />
            <Route path="/mcp/profiles" element={<Navigate to="/mcp/profile/default" replace />} />
            <Route path="/mcp/sources" element={<Navigate to="/mcp/tools" replace />} />
            <Route path="/mcp/server-tools" element={<Navigate to="/mcp/tools" replace />} />
            <Route path="/mcp/clients" element={<Navigate to="/mcp/profile/default" replace />} />
            <Route path="/mcp/routes" element={<Navigate to="/mcp/profile/default" replace />} />
            <Route path="/mcp/local-mode" element={<Navigate to="/mcp/profile/default" replace />} />
            <Route path="/mcp" element={<Navigate to="/mcp/profile/default" replace />} />
            <Route path="/tools/servertool" element={<Navigate to="/mcp/tools" replace />} />
            {/* Catch-all redirect for unknown routes (also covers legacy /zen/* links) */}
            <Route path="*" element={<Navigate to="/agent" replace />} />
        </Route>
    </>
);

export const navigationMemory = createNavigationMemory(appRoutes);

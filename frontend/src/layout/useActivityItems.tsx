import { ProjectIcon } from '@/features/design/ProjectIcon';
import { getProjectKindInfo } from '@tingly-dev/tingly-design/kinds';
import { SHELL_ROUTES } from '@/routes/shellRoutes';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SCENARIOS, getHiddenScenarios, getPinnedScenarios } from '@/features/scenario/scenarioRegistry';
import { OpenAI, Anthropic, Claude, Cursor, DeepSeek, OpenCode, Amp, Pi, WorkBuddy, Xcode, VSCode, Codex, ClaudeDesktop } from '@/components/BrandIcons';
import {
    SettingsApplications,
    BarChart as IconChartBar,
    Add as IconPlus,
    TextSnippet as IconFileText,
    Terminal as IconTerminal,
    Handyman as IconTools,
    Bolt as IconBolt,
    Settings as IconSettings,
    License as IconLicense,
    Speed as IconQuota,
    Key as IconKey,
    Shield as IconShield,
    Lock as IconLock,
    Embedding as IconEmbedding,
    Decisions as IconDecisions,
    DeleteOutline as IconTrash,
    Photo as IconPhoto,
    Palette as IconPalette,
    Cable as IconPlug,
    Users as IconUsers,
    Science as IconFlask,
    AiAgents as IconAiAgents,
    CircleOutlined as IconCustom,
    Code as IconCode,
    TestPipe as IconTestPipe,
    Folder as IconFolder,
    MoreHoriz as IconMore,
    Router as IconRouter,
    tablerMui,
} from '@/components/icons';
import { IconLibraryPhoto as TablerLibraryPhoto, IconWriting as TablerWriting } from '@tabler/icons-react';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { useProfileContext } from '@/contexts/ProfileContext';
import { useMCPProfiles } from '@/features/mcp/profileStore';
import { MCP_DEFAULT_PROFILE_ID } from '@/features/mcp/types';
import { DEFAULT_DRAWING_ID } from '@/features/image/imageProfileTypes';
import { setDesignProjects, useDesignProjects } from '@/services/designProjects';
import { useImageProfiles } from '@/features/image/imageProfileStore';
import { useTeamContext } from '@/contexts/TeamContext';
import { localTeams, orderTeams, teamPath } from '@/utils/team';
import type { ActivityItem, GatewayGroup, NavItem, NavItemBase } from './types';
import { useProjectsWaiting } from './useProjectsWaiting';
import ThumbImage from '@/features/image/ThumbImage';
import { THUMB_EDGE_BADGE } from '@/features/image/imageThumbnails';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

// The Projects sidebar body carries @tingly/projects; lazy so the package stays
// out of the eager bundle until the Projects item is open. With TeamRemoteNav
// below, the only places the nav loads a domain's UI, as lazy widgets rather
// than shared state.
const ProjectsNav = lazy(() => import('@/features/projects/ProjectsNav'));
// Team's Remote tree, under its own rows (.design/team-remote-hosts.md §4):
// the same Projects sidebar section, so lazy for the same reason.
const TeamRemoteNav = lazy(() => import('@/features/remoteHosts/TeamRemoteNav'));

const IconLibraryPhoto = tablerMui(TablerLibraryPhoto);
const IconWriting = tablerMui(TablerWriting);

/** The designs the sidebar lists before folding the rest behind "Show all". */
const DESIGN_FOLDED_COUNT = 8;
const VMODEL_PATH = '/credentials/virtual-models';

// The usage charts' URLs, one per time range (/dashboard/today, /dashboard/7d, …).
const DASHBOARD_RANGE_PATH = /^\/dashboard\/(today|yesterday|3d|7d|30d|90d)$/;

export function useActivityItems(usageSearch = '', pathname = ''): ActivityItem[] {
    const { t, i18n } = useTranslation();
    const locale = i18n?.language;
    const { skillIde, enableGuardrails, enableProjects, enableDesign, enableTeamRemoteHosts } = useFeatureFlags();
    const projectsWaiting = useProjectsWaiting(enableProjects);
    const { profiles } = useProfileContext();
    const designProjects = useDesignProjects();
    // Past this many designs the list folds behind a "Show all" row; the choice is remembered.
    const [designsExpanded, setDesignsExpanded] = useState(() => { try { return window.localStorage.getItem('nav.designs.expanded') === 'true'; } catch { return false; } });
    const toggleDesigns = () => setDesignsExpanded(open => {
        try { window.localStorage.setItem('nav.designs.expanded', String(!open)); } catch { /* the fold still works for this visit */ }
        return !open;
    });
    const drawing = pathname.startsWith('/image/') && pathname !== '/image/api';
    useEffect(() => {
        if (!enableDesign || !drawing) return;
        let active = true;
        // Old drawing deep links also need the recent projects, never the editor bundle.
        void import('@/features/design/client').then(async ({ connect, readProjects }) => {
            if (!active) return;
            const { list } = await readProjects(await connect());
            if (active) setDesignProjects(list);
        }).catch(() => { /* Drawing stays usable without a Design service. */ });
        return () => { active = false; };
    }, [drawing, enableDesign]);
    const imageProfiles = useImageProfiles();
    const mcpProfiles = useMCPProfiles();
    const { teams } = useTeamContext();

    const [hiddenScenarios, setHiddenScenarios] = useState<Set<string>>(() => getHiddenScenarios());
    useEffect(() => {
        const sync = () => setHiddenScenarios(getHiddenScenarios());
        window.addEventListener('scenario-visibility-change', sync);
        window.addEventListener('storage', sync);
        return () => {
            window.removeEventListener('scenario-visibility-change', sync);
            window.removeEventListener('storage', sync);
        };
    }, []);
    const [pinnedScenarios, setPinnedScenarios] = useState<string[]>(() => getPinnedScenarios());
    useEffect(() => {
        const sync = () => setPinnedScenarios(getPinnedScenarios());
        window.addEventListener('scenario-pinned-change', sync);
        window.addEventListener('storage', sync);
        return () => {
            window.removeEventListener('scenario-pinned-change', sync);
            window.removeEventListener('storage', sync);
        };
    }, []);
    const vmodelOff = hiddenScenarios.has('vmodel');

    return useMemo(() => {
        const claudeCodeProfiles = profiles['claude_code'] || [];
        const profileNavItems: NavItemBase[] = claudeCodeProfiles.map(p => ({
            path: `/agent/claude_code/profile/${p.id}`,
            // The profile is the subject of its row (ux-principles #9): its
            // own name leads; "Claude Code" + id is the caption. Rows used to
            // all read "Claude Code" with the name in grey underneath.
            label: p.name || p.id,
            subtitle: `${t('layout.nav.useClaudeCode', { defaultValue: 'Claude Code' })} · ${p.id}`,
            icon: <Claude size={20} />,
        }));
        const orderedTeams = orderTeams(teams);
        const range = new URLSearchParams(usageSearch).get('range');
        const usageLink = (path: string, label: string): NavItemBase => ({
            group: 'teamUsage', label, hint: label, icon: <IconUsers sx={{ fontSize: iconSize.lg }} />,
            path: range ? `${path}?range=${encodeURIComponent(range)}` : path,
            match: (pathname) => pathname === path,
        });
        const teamNavItems: NavItemBase[] = [
            {
                path: '/agent/team/keys',
                label: t('layout.teamKeys', {defaultValue: 'Team Keys'}),
                icon: <IconKey sx={{fontSize: iconSize.lg}} />,
                tooltip: t('layout.teamKeysTooltip'),
            },
            ...localTeams(orderedTeams).map(team => ({
                path: teamPath(team),
                label: team.name || team.slug,
                subtitle: team.slug,
                icon: <IconUsers sx={{fontSize: iconSize.lg}} />,
            })),
            {path: '#add-team', label: t('layout.addTeam'), icon: <IconPlus sx={{fontSize: iconSize.lg}} />},
        ];

        // Hidden agents stay in the list, flagged: the sidebar's edit mode
        // shows them (to un-hide), and drops them otherwise (see
        // withoutHidden in Layout).
        type HideableScenario = { id: string; nav: NavItemBase };
        const hintOf = (id: string) => {
            const s = SCENARIOS.find(x => x.id === (id === 'image-api' ? 'imagegen' : id));
            return s ? t(s.descKey) : undefined;
        };
        const flagged = (group: HideableScenario[]): NavItemBase[] =>
            group.map(s => ({ ...s.nav, hideId: s.id, hidden: hiddenScenarios.has(s.id), hint: hintOf(s.id), pinId: s.id, pinned: pinnedScenarios.includes(s.id) }));

        const codingTools = flagged([
            // Claude Desktop leads so all Claude-branded scenarios stay grouped
            // at the front, right after the Claude Code block.
            { id: 'claude_desktop', nav: { path: '/agent/claude_desktop', label: t('layout.nav.useClaudeDesktop', { defaultValue: 'Claude Desktop' }), icon: <ClaudeDesktop size={20} /> } },
            { id: 'codex', nav: { path: '/agent/codex', label: t('layout.nav.useCodex', { defaultValue: 'Codex' }), icon: <Codex size={20} /> } },
            { id: 'opencode', nav: { path: '/agent/opencode', label: t('layout.nav.useOpenCode', { defaultValue: 'OpenCode' }), icon: <OpenCode size={20} /> } },
            { id: 'amp', nav: { path: '/agent/amp', label: t('layout.nav.useAmp', { defaultValue: 'Amp' }), icon: <Amp size={20} grayscale /> } },
            { id: 'pi', nav: { path: '/agent/pi', label: t('layout.nav.usePi', { defaultValue: 'Pi' }), icon: <Pi size={20} /> } },
            { id: 'workbuddy', nav: { path: '/agent/workbuddy', label: t('layout.nav.useWorkBuddy', { defaultValue: 'WorkBuddy' }), icon: <WorkBuddy size={20} grayscale /> } },
            { id: 'dsh', nav: { path: '/agent/dsh', label: t('layout.nav.useDsh', { defaultValue: 'DeepSeek' }), icon: <DeepSeek size={20} /> } },
            { id: 'xcode', nav: { path: '/agent/xcode', label: t('layout.nav.useXcode', { defaultValue: 'Xcode' }), icon: <Xcode size={20} /> } },
            { id: 'vscode', nav: { path: '/agent/vscode', label: t('layout.nav.useVSCode', { defaultValue: 'VS Code' }), icon: <VSCode size={20} /> } },
            { id: 'cursor', nav: { path: '/agent/cursor', label: t('layout.nav.useCursor', { defaultValue: 'Cursor' }), icon: <Cursor size={20} grayscale /> } },
            // "custom" (bring-your-own-request-model) closes out the coding
            // tools group, right after the named integrations it's a fallback for.
            { id: 'custom', nav: { path: '/agent/custom', label: t('layout.nav.useCustom', { defaultValue: 'Custom' }), icon: <IconCustom sx={{ fontSize: iconSize.lg }} /> } },
        ]);
        const sdkTools = flagged([
            { id: 'vmodel', nav: { path: '/agent/vmodel', label: t('layout.virtualModelsNavLabel', { defaultValue: 'VModel' }), icon: <IconFlask sx={{ fontSize: iconSize.lg }} /> } },
            { id: 'openai', nav: { path: '/agent/openai', label: t('layout.nav.useOpenAI', { defaultValue: 'OpenAI' }), icon: <OpenAI size={20} /> } },
            { id: 'anthropic', nav: { path: '/agent/anthropic', label: t('layout.nav.useAnthropic', { defaultValue: 'Anthropic' }), icon: <Anthropic size={20} /> } },
            // Image API has its own visibility preference, separate from the drawing workspace.
            { id: 'image-api', nav: { path: '/image/api', label: t('layout.nav.useImageGen', { defaultValue: 'Image API' }), icon: <IconPlug /> } },
            { id: 'embed', nav: { path: '/agent/embed', label: t('layout.nav.useEmbed', { defaultValue: 'Embedding' }), icon: <IconEmbedding sx={{ fontSize: iconSize.lg }} /> } },
            { id: 'decisions', nav: { path: '/agent/decisions', label: t('layout.nav.useDecisions', { defaultValue: 'Decisions' }), icon: <IconDecisions sx={{ fontSize: iconSize.lg }} /> } },
        ]);

        // Pins stay outside the collapsible groups, in pin order, without duplicate links.
        const scenarioChildren: NavItem[] = [];
        for (const id of pinnedScenarios) {
            const row = [...codingTools, ...sdkTools].find(item => item.pinId === id);
            if (row) scenarioChildren.push(row);
        }
        const pushGroup = (group: GatewayGroup, rows: NavItemBase[]) => {
            if (scenarioChildren.length) scenarioChildren.push({ type: 'divider' });
            scenarioChildren.push(...rows.filter(row => !row.pinned).map(row => ({ ...row, group })));
        };
        const claudeCodeHidden = hiddenScenarios.has('claude_code');
        const claudeRows: NavItemBase[] = [{
            path: '/agent/claude_code',
            subtitle: t('layout.default'),
            label: t('layout.nav.useClaudeCode', { defaultValue: 'Claude Code' }),
            icon: <Claude size={20} />,
            hideId: 'claude_code',
            hidden: claudeCodeHidden,
            hint: hintOf('claude_code'),
        }];
        // Profiles and "Add Profile" belong to Claude Code: hidden with it.
        if (!claudeCodeHidden) {
            claudeRows.push(
                ...profileNavItems,
                { path: '#add-profile', label: t('layout.addProfile'), icon: <IconPlus sx={{ fontSize: iconSize.lg }} /> },
            );
        }
        pushGroup('Claude Code', claudeRows);
        pushGroup('Agents', codingTools);
        pushGroup('Team', teamNavItems);
        pushGroup('API', sdkTools);
        // Tools are always available; their existing routes and profiles live together.
        pushGroup('MCP', [
            { path: '/mcp/tools', label: t('mcp.workspace.toolsNav', { defaultValue: 'MCP Tools' }), icon: <IconTerminal sx={{ fontSize: iconSize.lg }} />, match: (path: string) => ['/mcp/tools', '/mcp/sources'].includes(path) },
            ...mcpProfiles.map((p): NavItemBase => ({
                path: `/mcp/profile/${p.id}`,
                // The profile is the subject of its row (ux-principles #9).
                label: p.id === MCP_DEFAULT_PROFILE_ID ? t('mcp.workspace.defaultNavName', { defaultValue: 'Default server' }) : p.name || p.id,
                subtitle: p.id === MCP_DEFAULT_PROFILE_ID ? t('mcp.workspace.defaultNavCaption', { defaultValue: 'Default profile' }) : t('mcp.workspace.profileCaption', { defaultValue: 'MCP profile' }),
                icon: <SettingsApplications sx={{ fontSize: iconSize.lg }} />,
            })),
            { path: '/mcp/profile/new', label: t('mcp.workspace.newProfileAction', { defaultValue: 'New profile' }), icon: <IconPlus sx={{ fontSize: iconSize.lg }} /> },
        ]);

        // Bench is always available; the other tools retain their own settings.
        const powerUps: NavItemBase[] = [
            { path: '/bench', label: t('layout.bench', { defaultValue: 'Bench' }), experimental: true, icon: <IconTestPipe sx={{ fontSize: iconSize.lg }} /> },
        ];
        if (enableGuardrails) {
            powerUps.push(
                { path: '/guardrails', label: t('layout.guardrails'), icon: <IconShield sx={{ fontSize: iconSize.lg }} /> },
                { path: '/guardrails/groups', label: t('layout.policyGroups'), icon: <IconLicense sx={{ fontSize: iconSize.lg }} /> },
                { path: '/guardrails/rules', label: t('layout.policies'), icon: <IconLicense sx={{ fontSize: iconSize.lg }} /> },
                { path: '/guardrails/history', label: t('layout.guardrailsHistory'), icon: <IconQuota sx={{ fontSize: iconSize.lg }} /> },
            );
        }
        if (skillIde) {
            powerUps.push({ path: '/prompt/skill', label: t('layout.skills'), icon: <IconBolt sx={{ fontSize: iconSize.lg }} /> });
        }
        pushGroup('Power-ups', powerUps);

        // The startup destination is independent of menu order.
        const workspaceGroup = { key: 'workspace', label: t('layout.nav.workspaceGroup', { defaultValue: 'Workspace' }) };
        const items: ActivityItem[] = [
            {
                key: 'dashboard',
                icon: <IconChartBar sx={{ fontSize: iconSize.lg }} />,
                label: t('layout.dashboard', { defaultValue: 'Dashboard' }),
                defaultPath: '/dashboard/today',
                children: [
                    // One row for the usage charts; the time range is a filter
                    // on that page (every /dashboard/<range> URL still works).
                    { group: 'dashboardOverview', path: '/dashboard/today', label: t('layout.usage', { defaultValue: 'Usage' }), icon: <IconChartBar sx={{ fontSize: iconSize.lg }} />, match: (p) => DASHBOARD_RANGE_PATH.test(p) },
                    { group: 'dashboardOverview', path: '/dashboard/quota-history', label: t('layout.quotaHistory', { defaultValue: 'Quota history' }), icon: <IconQuota sx={{ fontSize: iconSize.lg }} /> },
                    { group: 'dashboardOverview', path: SHELL_ROUTES.logs, label: t('layout.logs'), icon: <IconFileText sx={{ fontSize: iconSize.lg }} /> },
                    { type: 'divider' },
                    usageLink('/dashboard/users', t('layout.allTeams', { defaultValue: 'All teams' })),
                    ...localTeams(orderedTeams).map(team => usageLink(`/dashboard/users/${encodeURIComponent(team.id)}`, team.name || team.slug)),
                ],
            },
            // ── Use: agent ⇄ model, team, image ──
            {
                key: 'scenario',
                icon: <IconRouter sx={{ fontSize: iconSize.lg }} />,
                label: t('layout.nav.home'),
                railLabel: t('layout.nav.gatewayRail'),
                defaultPath: '/agent',
                children: scenarioChildren,
                // The rail expands in place to these; each opens its own
                // sidebar slice (.design/ui-redesign.md, 智能网关导航).
                sections: [
                    { key: 'agent', label: t('layout.nav.railAgent', { defaultValue: 'Agent' }), icon: <IconAiAgents sx={{ fontSize: iconSize.lg }} />, defaultPath: '/agent', groups: ['Claude Code', 'Agents', 'API'], ungrouped: true },
                    { key: 'team', label: t('layout.team', { defaultValue: 'Team' }), icon: <IconUsers sx={{ fontSize: iconSize.lg }} />, defaultPath: '/agent/team', groups: ['Team'],
                        claims: p => /^\/agent\/team(?:\/|$)/.test(p),
                        footer: enableTeamRemoteHosts ? (onNavigate: () => void) => (
                            <Suspense fallback={null}>
                                <TeamRemoteNav onNavigate={onNavigate} />
                            </Suspense>
                        ) : undefined,
                    },
                    // Tools: MCP first, then (after the group divider) Bench, Guardrails, Skills.
                    { key: 'tools', label: t('layout.tools', { defaultValue: 'Tools' }), icon: <IconTools sx={{ fontSize: iconSize.lg }} />, defaultPath: '/mcp/tools', groups: ['MCP', 'Power-ups'], claims: p => /^\/(mcp|bench|guardrails|prompt\/skill)(?:\/|$)/.test(p) },
                ],
            },
            // ── Workspace: Design and Projects fold under one rail entry
            // (.design/ui-redesign.md, 工作区); each keeps its own sidebar. ──
            {
                key: 'design',
                icon: <IconPalette sx={{ fontSize: iconSize.lg }} />,
                label: t('designWorkspace.title', { defaultValue: 'Design' }),
                railGroup: workspaceGroup,
                defaultPath: '/image/playground',
                children: [
                    { path: '/image/playground', label: t('imageProfile.new'), sectionActionFor: t('imageProfile.recent'), icon: <IconPlus sx={{ fontSize: iconSize.md }} /> },
                    ...[...imageProfiles].reverse().map((profile): NavItem => ({
                        path: `/image/profile/${profile.id}`,
                        label: profile.name,
                        hint: profile.name,
                        icon: profile.id === DEFAULT_DRAWING_ID ? <IconLock sx={{ fontSize: iconSize.md }} /> : profile.refs[0]
                            ? <ThumbImage src={profile.refs[0].previewUrl} alt="" edge={THUMB_EDGE_BADGE} sx={{ width: 16, height: 16, borderRadius: radius.chip }} />
                            : <IconPhoto sx={{ fontSize: iconSize.md }} />,
                    })),
                    // The prompt assistant and the asset library serve drawing, so they close
                    // the Image group, set off from the drawings by a rule when there are any.
                    ...(imageProfiles.length > 0 ? [{ type: 'divider', sub: true } satisfies NavItem] : []),
                    {
                        path: '/image/idea-to-prompt', label: t('imageProfile.assistant'), icon: <IconWriting />,
                        match: path => path === '/image/idea-to-prompt' || path === '/image/to-prompt',
                    },
                    { path: '/image/library', label: t('imageLibrary.title'), icon: <IconLibraryPhoto /> },
                    ...(enableDesign ? ([
                        { type: 'divider' },
                        { path: '/design/new/blank', label: t('designWorkspace.new'), sectionActionFor: t('designWorkspace.recent'), sectionTo: '/design', sectionToLabel: t('designWorkspace.projects'),
                            sectionSearchLabel: t('designWorkspace.search'),
                            match: path => path === '/design' || path === '/design/trash/list' || path.startsWith('/design/new/'), sectionExtra: { path: '/design/trash/list', label: t('designWorkspace.trash'), icon: <IconTrash sx={{ fontSize: iconSize.md }} /> }, icon: <IconPlus sx={{ fontSize: iconSize.md }} /> },
                        ...(designsExpanded ? designProjects : designProjects.filter((p, i) => i < DESIGN_FOLDED_COUNT || pathname === `/design/${p.name}`)).map((p): NavItem => ({
                            path: `/design/${p.name}`, label: p.title || p.name,
                            hint: `${p.title || p.name} · ${getProjectKindInfo(p.kind, { locale }).label}`, icon: <ProjectIcon kind={p.kind} />,
                        })),
                        ...(designProjects.length > DESIGN_FOLDED_COUNT ? [{
                            path: '#designs-toggle', onActivate: toggleDesigns, icon: <IconMore />,
                            label: designsExpanded ? t('designWorkspace.showLess') : t('designWorkspace.showAll', { count: designProjects.length }),
                        } satisfies NavItem] : []),
                    ] satisfies NavItem[]) : ([
                        { type: 'divider' },
                        { path: '#enable-design', label: 'Tingly-Design', match: path => path === '/design' || path.startsWith('/design/') },
                    ] satisfies NavItem[])),
                ],
            },
            // Projects — every place Claude Code works from the browser:
            // projects, where a coordinator runs each task as a thread, and
            // plain working folders (.design/projects.md). Its sidebar lists
            // the projects and folders themselves (ProjectsNav), not pages.
            // The dot says a thread waits on you.
            ...([{
                key: 'projects',
                icon: <IconFolder sx={{ fontSize: iconSize.lg }} />,
                label: t('layout.workspace', { defaultValue: 'Projects' }),
                railLabel: t('layout.workspaceRail', { defaultValue: 'Projects' }),
                defaultPath: '/workspace',
                railGroup: workspaceGroup,
                attention: projectsWaiting ? t('layout.projectsWaiting') : undefined,
                sidebar: enableProjects ? (onNavigate: () => void) => (
                    <Suspense fallback={null}>
                        <ProjectsNav onNavigate={onNavigate} />
                    </Suspense>
                ) : undefined,
                children: [
                    { path: '/workspace', label: t('layout.projects'), match: (p: string) => p === '/workspace' || p === '/projects' || p.startsWith('/projects/') || p.startsWith('/remote-hosts/') || p === '/bots' || p.startsWith('/bots/') || p.startsWith('/remote-agent') || p === '/notify' },
                ],
            }] as ActivityItem[]),
            // ── Configuration: set once, rarely revisited ──
            {
                key: 'credential',
                icon: <IconLock sx={{ fontSize: iconSize.lg }} />,
                label: t('layout.nav.credential', { defaultValue: 'Credentials' }),
                railDivider: true,
                defaultPath: '/credentials',
                children: [
                    // With the VModel power-up off the page stays reachable by URL
                    // and keeps this rail item lit, but loses its sidebar row.
                    {
                        path: '/credentials',
                        label: t('layout.credentialsAiKeys', { defaultValue: 'AI keys' }),
                        icon: <IconKey sx={{ fontSize: iconSize.lg }} />,
                        ...(vmodelOff ? { match: (p: string) => p === '/credentials' || p === VMODEL_PATH } : {}),
                    },
                    // Secrets Tingly Box issues, and the keys tools use
                    // (.design/credentials-section.md).
                    { path: '/credentials/system', label: t('layout.credentialsSystem', { defaultValue: 'System' }), icon: <IconShield sx={{ fontSize: iconSize.lg }} /> },
                    { path: '/credentials/tools', label: t('layout.credentialsTools', { defaultValue: 'Tools' }), icon: <IconTools sx={{ fontSize: iconSize.lg }} /> },
                    // VModel is a power-up (PowerUpsMenu), off by default: the
                    // built-in synthetic providers are for onboarding and
                    // dry-runs, not credentials the user owns.
                    ...(vmodelOff ? [] : [{
                        path: VMODEL_PATH,
                        // Abbreviated here only — the sidebar is the tight spot;
                        // the page itself (VirtualModelsPage) keeps the full
                        // "Virtual Models" title via the shared layout.virtualModels key.
                        label: t('layout.virtualModelsNavLabel', { defaultValue: 'VModel' }),
                        icon: <IconFlask sx={{ fontSize: iconSize.lg }} />,
                        tooltip: t('layout.virtualModelsTooltip', {
                            defaultValue: 'Built-in synthetic model providers for onboarding and dry-runs.',
                        }),
                    }]),
                ],
            },
            // System has no rail icon: it opens from the gear at the foot of
            // the rail (the settings menu's "All settings"), and keeps its
            // sidebar here.
            {
                key: 'system',
                railHidden: true,
                icon: <IconSettings sx={{ fontSize: iconSize.lg }} />,
                label: t('layout.system'),
                defaultPath: '/system',
                children: [
                    { path: '/system', label: t('layout.general'), icon: <IconSettings sx={{ fontSize: iconSize.lg }} /> },
                    { path: '/access-control', label: t('layout.accessControl'), icon: <IconShield sx={{ fontSize: iconSize.lg }} /> },
                    { path: '/system/experimental', label: t('layout.experimental'), icon: <IconFlask sx={{ fontSize: iconSize.lg }} /> },
                    { path: '/system/develop', label: t('layout.develop'), icon: <IconCode sx={{ fontSize: iconSize.lg }} /> },
                ],
            },
        ];

        return items;
    }, [designsExpanded, pathname, t, skillIde, enableGuardrails, enableProjects, enableDesign, enableTeamRemoteHosts, projectsWaiting, profiles, designProjects, imageProfiles, mcpProfiles, teams, usageSearch, hiddenScenarios, pinnedScenarios, vmodelOff, locale]);
}

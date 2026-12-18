import { Box, ClickAwayListener, Divider, Drawer, GlobalStyles, IconButton, Tooltip, Stack } from '@mui/material';
import { fullViewportHeight } from '@tingly/ui/theme/viewport';
import { Menu as IconMenu, Visibility as IconVisibility, Check as IconCheck, tablerMui } from '@/components/icons';
import { IconLayoutSidebarLeftCollapse, IconPower } from '@tabler/icons-react';
import { Fragment, lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { activityBarWidth, sidebarWidth } from './constants';
import { mobileContentSx, mobileMenuButtonSx, mobileNavigationBarSx } from './styles';
import { ActivityBar } from './ActivityBar.tsx';
import { Sidebar } from './Sidebar';
import { GroupedNav } from './GroupedNav';
import { SIDEBAR_DIVIDER_SX } from '@tingly/ui/theme/nav';
import { useActivityItems } from './useActivityItems.tsx';
import { resolveActiveActivity } from './activeActivity';
import { SidebarCollapsedProvider, useSidebarCollapsed } from './useSidebarCollapsed';
import type { ActivityItem, LayoutProps, RailSection } from './types';
import { resolveActiveSection, sectionChildren, useRailOpen } from './railSections';
import { FloatingStatusIndicators } from '../components/FloatingStatusIndicators';
import { syncUiPrefs } from '../services/uiPrefs';
import { useHiddenScenarios, usePinnedScenarios } from '@/features/scenario/scenarioRegistry';
import { rememberAgentPath } from '@/features/scenario/lastAgent';
import { CoachMark } from '@tingly/ui';
import { useOneTimeTip } from '@/hooks/useOneTimeTip';
import { AGENT_VISIBILITY_TIP_KEY } from '@/utils/onboardingFlags';
import type { NavItem } from './types';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { prefetchLikelyRoutes, projectsShell } from '@/routes/routeChunks';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { announceFeatureDisabled, FEATURE_DISABLED_EVENT } from './featureNotice';
import { useUiShell } from '@/shell/uiShell';

// Outside edit mode hidden rows go, and so does any divider they leave
// leading, trailing or doubled.
const withoutHidden = (items: NavItem[]): NavItem[] => {
    const kept = items.filter(item => item.type === 'divider' || !item.hidden);
    return kept.filter((item, i) => item.type !== 'divider'
        || (i > 0 && i < kept.length - 1 && kept[i + 1].type !== 'divider'));
};

const IconCollapseSidebar = tablerMui(IconLayoutSidebarLeftCollapse);

const MobileNavigationBar = ({ onMenuClick }: { onMenuClick: () => void }) => (
    <Box
        sx={mobileNavigationBarSx}
    >
        <IconButton
            color="primary"
            aria-label="Open navigation menu"
            onClick={onMenuClick}
            sx={mobileMenuButtonSx}
        >
            <IconMenu sx={{ fontSize: 24 }} />
        </IconButton>
    </Box>
);

const LayoutInner = ({ children }: LayoutProps) => {
    const { t } = useTranslation();
    const location = useLocation();
    const navigate = useNavigate();
    const notify = useNotify();
    const flags = useFeatureFlags();
    const [mobileOpen, setMobileOpen] = useState(false);

    // Layout only renders after sign-in: bring this surface's UI prefs in
    // line with the server's (see services/uiPrefs.ts).
    useEffect(() => {
        void syncUiPrefs();
    }, []);

    // With the Workspace on, fetch its pages once this one has settled, so a
    // click in its sidebar does not wait for a chunk (routes/routeChunks.ts).
    useEffect(() => {
        if (flags.enableProjects) prefetchLikelyRoutes();
    }, [flags.enableProjects]);

    const activityItems = useActivityItems(location.pathname.startsWith('/dashboard/users') ? location.search : '', location.pathname);
    const { collapsed: sidebarCollapsed, toggle: toggleSidebar } = useSidebarCollapsed();

    // The tray hub is a compact, chrome-free landing page — it renders inside
    // Layout for auth/context, but the VS Code-like nav would overwhelm its
    // small window and duplicate the hub's own status row.
    const isHubPage = location.pathname === '/hub';
    // Projects' pages are work surfaces that lay out their own spacing
    // (full-height split views), so they get the content area edge to edge,
    // clear of the mobile menu bar only.
    const isWorkSurface = /^\/design\/[^/]+$/.test(location.pathname) || location.pathname === '/workspace' || location.pathname === '/projects' || location.pathname.startsWith('/projects/');

    // Determine active activity from current path, falling back to localStorage
    const activeActivity = useMemo(
        () => resolveActiveActivity(activityItems, location.pathname, sessionStorage.getItem('layout.activeActivity') || localStorage.getItem('layout.activeActivity')),
        [activityItems, location.pathname],
    );

    // Persist the active activity for cross-session boot. Each activity
    // re-opens at its defaultPath (the scenario activity opens its overview).
    useEffect(() => {
        sessionStorage.setItem('layout.activeActivity', activeActivity);
        localStorage.setItem('layout.activeActivity', activeActivity);
    }, [activeActivity, location.pathname]);

    // Agent pages are what /agent (the rail item and the landing) reopens.
    useEffect(() => {
        rememberAgentPath(location.pathname);
    }, [location.pathname]);

    // Edit mode of the Agent sidebar: every agent, hidden ones included,
    // each with its visibility toggle. It replaced the /agent card page.
    const [editingAgents, setEditingAgents] = useState(false);
    const { toggleHidden } = useHiddenScenarios();
    const { togglePinned } = usePinnedScenarios();
    const { dismissed: tipDismissed, dismiss: dismissTip } = useOneTimeTip(AGENT_VISIBILITY_TIP_KEY);
    const [disabledNotice, setDisabledNotice] = useState<{ name: string; anchor: HTMLElement } | null>(null);
    const [featureBusy, setFeatureBusy] = useState(false);
    useEffect(() => {
        const onDisabled = (event: Event) => {
            // The rail is mounted twice (desktop and mobile). Anchor to the
            // visible settings button, not the rail or the mobile menu button.
            const anchor = Array.from(document.querySelectorAll<HTMLElement>('[data-settings-anchor]'))
                .find(el => el.offsetParent !== null);
            if (anchor) setDisabledNotice({ name: (event as CustomEvent<string>).detail, anchor });
        };
        window.addEventListener(FEATURE_DISABLED_EVENT, onDisabled);
        return () => window.removeEventListener(FEATURE_DISABLED_EVENT, onDisabled);
    }, []);
    // The header renders in both the desktop nav and the (kept-mounted)
    // mobile drawer; anchor the callout to whichever eye is on screen.
    const [eyeEl, setEyeEl] = useState<HTMLElement | null>(null);
    const eyeRef = useCallback((el: HTMLElement | null) => {
        if (el && el.offsetParent !== null) setEyeEl(el);
    }, []);

    // An expandable rail item (Gateway) shows one section's rows at a time:
    // the section the URL belongs to (railSections.ts).
    const activeItem = activityItems.find(item => item.key === activeActivity);
    const activeSection = useMemo(
        () => resolveActiveSection(activeItem, location.pathname, sessionStorage.getItem('layout.railSection')),
        [activeItem, location.pathname],
    );
    useEffect(() => {
        if (activeSection) sessionStorage.setItem('layout.railSection', activeSection.key);
    }, [activeSection]);
    // Agent visibility editing lives in the Agent section only.
    const canEditAgents = activeActivity === 'scenario' && (!activeSection || activeSection.key === 'agent');
    useEffect(() => {
        if (!canEditAgents) setEditingAgents(false);
    }, [canEditAgents]);
    const rail = useRailOpen(activeActivity, activityItems);

    const sidebarItems = useMemo(() => {
        const children = activeItem && activeSection ? sectionChildren(activeItem, activeSection) : activeItem?.children || [];
        return editingAgents ? children : withoutHidden(children);
    }, [activeItem, activeSection, editingAgents]);

    // A rail group (Workspace) has one sidebar: its members' sidebars one
    // under another, each under its own foldable group headers.
    const group = activeItem?.railGroup;
    const groupSidebar = useMemo(() => {
        if (!group) return undefined;
        const members = activityItems.filter(item => item.railGroup?.key === group.key);
        return (onNavigate: () => void) => members.map((member, i) => {
            const rows = member.children ?? [];
            const current = rows.find(row => row.type !== 'divider' && !row.path.startsWith('#') && (row.match ? row.match(location.pathname) : row.path === location.pathname));
            return (
                <Fragment key={member.key}>
                    {i > 0 && <Divider sx={SIDEBAR_DIVIDER_SX} />}
                    {member.sidebar ? member.sidebar(onNavigate) : <GroupedNav items={rows} current={current} onClose={onNavigate} />}
                </Fragment>
            );
        });
    }, [group, activityItems, location.pathname]);
    const activeSidebar = groupSidebar ?? activeItem?.sidebar;
    const hasSidebar = !!activeSidebar || sidebarItems.filter(item => item.type !== 'divider').length > 1;

    const activeActivityLabel = activeSection?.label ?? group?.label ?? activeItem?.label ?? '';

    // Navigation itself now happens via ActivityBar's own <RouterLink> (so
    // right-click "copy link"/"open in new tab" work on level-1 items), so
    // this only handles the side effects the click triggers alongside it.
    // With the sidebar collapsed, clicking a rail item that has pages to
    // choose between shows its sidebar as a flyout over the content, so the
    // pages stay one click away; picking one (or clicking elsewhere) closes it.
    const [flyoutOpen, setFlyoutOpen] = useState(false);

    const handleActivityClick = (item: ActivityItem) => {
        const hasSidebarItems = !!item.sidebar || (item.children?.filter(child => child.type !== 'divider').length ?? 0) > 1;
        if (!hasSidebarItems) {
            setMobileOpen(false);
        }
        setFlyoutOpen(sidebarCollapsed && hasSidebarItems);

        sessionStorage.setItem('layout.activeActivity', item.key);
    };

    const handleSectionClick = (item: ActivityItem, section: RailSection) => {
        const hasSidebarItems = sectionChildren(item, section).filter(child => child.type !== 'divider').length > 1;
        if (!hasSidebarItems) setMobileOpen(false);
        setFlyoutOpen(sidebarCollapsed && hasSidebarItems);
        sessionStorage.setItem('layout.activeActivity', item.key);
        sessionStorage.setItem('layout.railSection', section.key);
    };

    // Sidebar header actions: the collapse toggle always sits in the header
    // (it owns the Sidebar, so it lives on it). The scenario activity also
    // exposes a quick link to manage which agents are visible.
    const collapseButton = (
        <Tooltip title={t('layout.sidebar.collapse')} arrow placement="bottom">
            <IconButton
                size="small"
                onClick={toggleSidebar}
                aria-label={t('layout.sidebar.collapse')}
                sx={{
                    color: 'text.secondary',
                    '&:hover': { color: 'primary.main' },
                }}
            >
                <IconCollapseSidebar sx={{ fontSize: 18 }} />
            </IconButton>
        </Tooltip>
    );

    const canDisableProjects = activeActivity === 'projects' && flags.enableProjects;
    const disableProjects = async () => {
        if (!canDisableProjects || featureBusy) return;
        setFeatureBusy(true);
        try {
            const result = await api.setScenarioFlag('_global', 'projects', false);
            if (!result.success) throw new Error('Feature update rejected');
            await flags.refresh();
        } catch {
            notify.error(t('system.experimentalFeatures.enableFailed'));
            return;
        } finally { setFeatureBusy(false); }
        navigate('/agent');
        announceFeatureDisabled(activeActivityLabel);
    };

    const sidebarHeaderAction = (
        <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
            {canDisableProjects && (
                <Tooltip title={t('layout.featureSwitch.disable', { name: activeActivityLabel })} arrow placement="bottom">
                    <IconButton size="small" disabled={featureBusy || flags.loading}
                        aria-label={t('layout.featureSwitch.disable', { name: activeActivityLabel })} onClick={() => void disableProjects()} sx={{ color: 'text.secondary' }}>
                        <IconPower size={18} />
                    </IconButton>
                </Tooltip>
            )}
            {canEditAgents && (
                <Tooltip
                    title={editingAgents ? t('layout.sidebar.doneEditing') : t('scenarioOverview.editTooltip')}
                    arrow
                    placement="bottom"
                >
                    <IconButton
                        ref={eyeRef}
                        size="small"
                        onClick={() => {
                            setEditingAgents(v => !v);
                            dismissTip();
                        }}
                        aria-pressed={editingAgents}
                        aria-label={editingAgents ? t('layout.sidebar.doneEditing') : t('scenarioOverview.editTooltip')}
                        sx={{
                            color: editingAgents ? 'primary.main' : 'text.secondary',
                            '&:hover': { color: 'primary.main' },
                        }}
                    >
                        {editingAgents ? <IconCheck sx={{ fontSize: 16 }} /> : <IconVisibility sx={{ fontSize: 16 }} />}
                    </IconButton>
                </Tooltip>
            )}
            {collapseButton}
        </Stack>
    );

    const showTip = !disabledNotice && !tipDismissed && canEditAgents && hasSidebar && !sidebarCollapsed && !!eyeEl && eyeEl.isConnected;
    const visibilityTip = (
        <CoachMark
            open={showTip}
            anchorEl={eyeEl}
            title={t('layout.coachMarks.agentVisibility.title')}
            text={t('layout.coachMarks.agentVisibility.text')}
            gotItLabel={t('layout.coachMarks.gotIt')}
            onDismiss={dismissTip}
        />
    );

    const navigationContent = (
        <Box data-nav-rail sx={{ display: 'flex', height: '100%', position: 'relative' }}>
            <ActivityBar
                activityItems={activityItems}
                activeActivity={activeActivity}
                onActivityClick={handleActivityClick}
                activeSection={activeSection?.key}
                onSectionClick={handleSectionClick}
                isOpen={rail.isOpen}
                setOpen={rail.setOpen}
                onStandaloneNavigate={() => setMobileOpen(false)}
                // One callout at a time: the rail's waits for this one.
                tipsBlocked={showTip || !!disabledNotice}
            />
            {hasSidebar && !sidebarCollapsed && (
                <Sidebar
                    sidebarItems={sidebarItems}
                    body={activeSidebar}
                    activeActivityLabel={activeActivityLabel}
                    onClose={() => setMobileOpen(false)}
                    headerAction={sidebarHeaderAction}
                    editing={editingAgents}
                    groupHeadings={!activeSection}
                    onToggleHidden={toggleHidden}
                    onTogglePinned={togglePinned}
                />
            )}
            {hasSidebar && sidebarCollapsed && flyoutOpen && (
                <ClickAwayListener
                    onClickAway={(e) => {
                        // The rail's own clicks decide open/closed themselves.
                        if ((e.target as Element | null)?.closest?.('[data-nav-rail]')) return;
                        setFlyoutOpen(false);
                    }}
                >
                    <Box sx={{ position: 'absolute', left: '100%', top: 0, bottom: 0, zIndex: Z_INDEX.drawer + 2, boxShadow: 8, bgcolor: 'background.paper' }}>
                        <Sidebar
                            sidebarItems={sidebarItems}
                            body={activeSidebar}
                            activeActivityLabel={activeActivityLabel}
                            onClose={() => { setFlyoutOpen(false); setMobileOpen(false); }}
                            headerAction={sidebarHeaderAction}
                            editing={editingAgents}
                            groupHeadings={!activeSection}
                            onToggleHidden={toggleHidden}
                    onTogglePinned={togglePinned}
                        />
                    </Box>
                </ClickAwayListener>
            )}
        </Box>
    );

    return (
        <Box sx={{ display: 'flex', ...fullViewportHeight, overflow: 'hidden', position: 'relative', zIndex: Z_INDEX.main }}>
            {/* The app is a fixed shell: only its own panels scroll. Locking the
                document keeps a portal (popper, coach mark, floating window)
                from growing the page and giving it a second, outer scrollbar. */}
            <GlobalStyles styles={{ 'html, body': { overflow: 'hidden' } }} />
            {visibilityTip}
            <CoachMark open={!!disabledNotice} anchorEl={disabledNotice?.anchor ?? null} align="bottom"
                title={t('layout.featureSwitch.disabledTitle', { name: disabledNotice?.name })}
                text={t('layout.featureSwitch.disabledText')} gotItLabel={t('layout.coachMarks.gotIt')} onDismiss={() => setDisabledNotice(null)} />
            {!isHubPage && <FloatingStatusIndicators />}

            {!isHubPage && (
                <>
                    {/* Desktop nav */}
                    <Box component="nav" sx={{ display: { xs: 'none', md: 'flex' }, height: '100%', position: 'relative', zIndex: Z_INDEX.drawer + 1 }}>
                        {navigationContent}
                    </Box>

                    {/* Mobile Drawer */}
                    <Drawer
                        variant="temporary"
                        open={mobileOpen}
                        onClose={() => setMobileOpen(false)}
                        ModalProps={{ keepMounted: true }}
                        sx={{
                            display: { xs: 'block', md: 'none' },
                            '& .MuiDrawer-paper': {
                                boxSizing: 'border-box',
                                width: hasSidebar ? activityBarWidth + sidebarWidth : activityBarWidth,
                                zIndex: Z_INDEX.drawer,
                            },
                        }}
                    >
                        {navigationContent}
                    </Drawer>

                    <MobileNavigationBar onMenuClick={() => setMobileOpen(!mobileOpen)} />
                </>
            )}

            {/* Main content */}
            <Box
                component="main"
                sx={{ flexGrow: 1, ...fullViewportHeight, display: 'flex', flexDirection: 'column', overflowX: 'hidden', position: 'relative', zIndex: 1 }}
            >
                {/* The hub panel is full-bleed: no mobile toolbar exists on
                    /hub (nav is hidden above), so mobileContentSx's xs
                    padding-top would just be 72px of dead space. */}
                <Box sx={isHubPage ? { flex: 1, minHeight: 0, overflow: 'hidden' } : isWorkSurface ? { flex: 1, minHeight: 0, overflow: 'hidden', display: 'flex', flexDirection: 'column', pt: { xs: 7, md: 0 } } : mobileContentSx}>
                    {children ?? <Outlet />}
                </Box>
            </Box>

        </Box>
    );
};

const ProjectsNotifications = lazy(async () => ({ default: (await projectsShell()).ProjectsNotifications }));
// The phone shell is its own chunk: desktop never loads it.
const MobileShell = lazy(() => import('@/shell/MobileShell'));

// The collapse state is shared between ActivityBar (toggle) and the Sidebar
// slot here, so the provider is mounted at the Layout boundary — both children
// consume the same context. The tray hub is a desktop window and keeps the
// desktop layout whatever the shell preference.
const Shell = ({ children }: LayoutProps) => {
    const { shell } = useUiShell();
    const { pathname } = useLocation();
    if (shell === 'mobile' && pathname !== '/hub') {
        return (
            <Suspense fallback={null}>
                <MobileShell>{children}</MobileShell>
            </Suspense>
        );
    }
    return (
        <SidebarCollapsedProvider>
            <LayoutInner>{children}</LayoutInner>
        </SidebarCollapsedProvider>
    );
};

const Layout = ({ children }: LayoutProps) => {
    const { enableProjects } = useFeatureFlags();
    const { pathname } = useLocation();
    return (
        <>
            <Shell>{children}</Shell>
            {enableProjects && pathname !== '/hub' && (
                <Suspense fallback={null}><ProjectsNotifications /></Suspense>
            )}
        </>
    );
};

export default Layout;

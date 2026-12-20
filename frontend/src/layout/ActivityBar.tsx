import { Settings as IconSettings, ChevronRight as IconChevronRight, Lightbulb as IconLightbulb, Error as IconAlertCircle, Star as IconStar, ExpandMore as IconExpandMore } from '@/components/icons';
import { displayVersion } from '@/utils/version';
import { Badge, Box, Collapse, Divider, IconButton, ListItemButton, ListItemIcon, Tooltip, Typography } from '@mui/material';
import React, { Suspense, lazy, useCallback, useState } from 'react';
import { Link as RouterLink, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useVersion as useAppVersion } from '../contexts/VersionContext';
import { useHealth } from '../contexts/HealthContext';
import {
    activityBarWidth,
    footerHeight,
} from './constants';
import {
    activityBottomClusterSx,
    activityBottomItemSx,
    activityExpandHandleSx,
    activityIconsScrollSx,
    activityItemSx,
    railFocusSx,
    navRowSelectedSx,
    activityLogoButtonSx,
    activityLogoCellSx,
    activityRailSx,
} from './styles';
import { REPO_URL } from './links';
import { useSidebarCollapsed } from './useSidebarCollapsed';
import type { ActivityItem, RailSection } from './types';
import { onRailKeyDown } from './railKeys';
import { PreferencesMenu } from './PreferencesMenu';
import { QuotaMenu } from './QuotaMenu';
import { CoachMark } from '@tingly/ui';
import { useOneTimeTip } from '@/hooks/useOneTimeTip';
import { POWER_UPS_TIP_KEY, WORKSPACE_TIP_KEY } from '@/utils/onboardingFlags';
import { fontSizes } from '@tingly/ui/theme/fonts';

// Mock data profile switch: on the dev server in mock mode only. Loaded
// lazily so a production build has neither the switch nor the mock config.
const MockProfileSwitch = import.meta.env.DEV && import.meta.env.VITE_USE_MOCK === 'true'
    ? lazy(() => import('./MockProfileSwitch').then((module) => ({ default: module.MockProfileSwitch })))
    : null;

const railLabelSx = (active: boolean) => ({
    fontWeight: active ? 600 : 400,
    color: 'inherit',
    textAlign: 'center',
    lineHeight: 1.2,
    maxWidth: '100%',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
}) as const;

type RailBlock =
    | { type: 'item'; item: ActivityItem }
    | { type: 'group'; group: NonNullable<ActivityItem['railGroup']>; items: ActivityItem[] };

/** The rail's entries in order: adjacent items of one `railGroup` become one group. */
export function railBlocks(items: ActivityItem[]): RailBlock[] {
    const blocks: RailBlock[] = [];
    for (const item of items) {
        const last = blocks[blocks.length - 1];
        if (item.railGroup && last?.type === 'group' && last.group.key === item.railGroup.key) last.items.push(item);
        else if (item.railGroup) blocks.push({ type: 'group', group: item.railGroup, items: [item] });
        else blocks.push({ type: 'item', item });
    }
    return blocks;
}

const alwaysOpen = () => true;

interface ActivityBarProps {
    activityItems: ActivityItem[];
    activeActivity: string;
    onActivityClick: (item: ActivityItem) => void;
    /** The open page's section of an expandable item (Gateway → Agent, Team, …). */
    activeSection?: string;
    onSectionClick?: (item: ActivityItem, section: RailSection) => void;
    /** Which rail groups are unfolded (each on its own; railSections.useRailOpen). */
    isOpen?: (key: string) => boolean;
    setOpen?: (key: string, open: boolean) => void;
    onStandaloneNavigate?: () => void;
    /** Another callout is showing; hold this one back until it closes. */
    tipsBlocked?: boolean;
}

export const ActivityBar: React.FC<ActivityBarProps> = ({
    activityItems,
    activeActivity,
    onActivityClick,
    activeSection,
    onSectionClick,
    isOpen = alwaysOpen,
    setOpen,
    onStandaloneNavigate,
    tipsBlocked = false,
}) => {
    const { t } = useTranslation();
    const location = useLocation();
    const { currentVersion } = useAppVersion();
    const [preferencesAnchorEl, setPreferencesAnchorEl] = useState<HTMLElement | null>(null);
    const { isHealthy, showDisconnectDialog } = useHealth();
    const showDisconnected = !isHealthy;
    const isHelpActive = location.pathname === '/help';
    const { collapsed: sidebarCollapsed, toggle: toggleSidebar } = useSidebarCollapsed();
    const { dismissed: powerUpsTipDismissed, dismiss: dismissPowerUpsTip } = useOneTimeTip(POWER_UPS_TIP_KEY);
    const { dismissed: workspaceTipDismissed, dismiss: dismissWorkspaceTip } = useOneTimeTip(WORKSPACE_TIP_KEY);
    const [workspaceEl, setWorkspaceEl] = useState<HTMLElement | null>(null);
    const workspaceRef = useCallback((el: HTMLElement | null) => { if (el && el.offsetParent !== null) setWorkspaceEl(el); }, []);
    // The rail renders in both the desktop nav and the (kept-mounted) mobile
    // drawer; only the copy on screen anchors the callout.
    const [userButtonEl, setUserButtonEl] = useState<HTMLElement | null>(null);
    const userButtonRef = useCallback((el: HTMLElement | null) => {
        if (el && el.offsetParent !== null) setUserButtonEl(el);
    }, []);

    // A group of the rail (Gateway → Agent, Team, Tools; Workspace → Design,
    // Projects), set off by dividers. Its header is a rail item like any
    // other, the group's icon over its name, with a small caret at the right
    // edge, and folds the group (each on its own, remembered). The members
    // are text-only rows, so an icon means "a top-level entry" and plain text
    // "one of its pages" (comparison build, 2026-12-20). A header never
    // carries its members' dots, folded or not (user, 2026-12-19).
    const railGroup = ({ key, label, title = label, icon, active, ref, rows }: {
        key: string; label: string; title?: string; icon: React.ReactNode; active: boolean;
        ref?: React.Ref<HTMLDivElement>; rows: React.ReactNode;
    }) => {
        const open = isOpen(key);
        const groupId = `rail-sections-${key}`;
        const Caret = open ? IconExpandMore : IconChevronRight;
        return (
            <Box key={`group-${key}`}>
                <ListItemButton
                    ref={ref}
                    data-rail-item
                    data-rail-parent={key}
                    aria-expanded={open}
                    aria-controls={groupId}
                    title={title}
                    onClick={() => setOpen?.(key, !open)}
                    sx={activityItemSx({
                        ...railFocusSx,
                        color: active ? 'text.primary' : 'text.secondary',
                        '&:hover': { bgcolor: 'action.hover', color: 'text.primary', '& .rail-caret': { color: 'text.primary' } },
                    })}
                >
                    <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>{icon}</ListItemIcon>
                    <Typography variant="caption" sx={railLabelSx(true)}>{label}</Typography>
                    {/* The caret sits beside the icon, at the top-right corner, so
                        the name keeps the row's full width ("Workspace"). */}
                    <Caret className="rail-caret" aria-hidden sx={{ position: 'absolute', right: 6, top: 8, fontSize: 14, color: 'text.disabled' }} />
                </ListItemButton>
                <Collapse in={open} timeout={150} unmountOnExit>
                    <Box id={groupId} role="group" aria-label={title} sx={{ display: 'flex', flexDirection: 'column' }}>
                        {rows}
                    </Box>
                </Collapse>
            </Box>
        );
    };
    const railDivider = (key: string) => <Divider key={key} sx={{ mx: 2, my: 0.75 }} />;

    // A member of a group: a text-only row, shorter than an item.
    const memberRow = ({ key, label, title = label, to, active, attention, childOf, ref, onClick }: {
        key: string; label: string; title?: string; to?: string; active: boolean; attention?: string;
        childOf: string; ref?: React.Ref<HTMLDivElement>; onClick: () => void;
    }) => (
        <ListItemButton
            key={key}
            ref={ref}
            data-rail-item
            data-rail-child={childOf}
            component={to ? RouterLink : 'div'}
            to={to}
            title={title}
            aria-current={active ? 'page' : undefined}
            onClick={onClick}
            sx={activityItemSx({
                ...railFocusSx,
                // Touch rows in the drawer stay at least 44px.
                minHeight: { xs: 44, md: 32 }, py: 0.25,
                '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                ...(active && navRowSelectedSx),
            })}
        >
            <Box component="span" sx={{ position: 'relative', maxWidth: '100%', display: 'flex' }}>
                <Typography variant="caption" sx={railLabelSx(active)}>{label}</Typography>
                {/* The item's own dot, beside its label (there is no icon to carry it). */}
                <Badge color="warning" variant="dot" invisible={!attention} title={attention} aria-label={attention} sx={{ position: 'absolute', top: 2, right: -4 }}>
                    <span />
                </Badge>
            </Box>
        </ListItemButton>
    );

    // A rail entry that opens an activity.
    const itemButton = (item: ActivityItem) => {
        const isActiveItem = activeActivity === item.key;
        // Mirrors Layout.handleActivityClick's own targetPath logic, so the
        // rendered href always matches where a click would actually navigate —
        // even for activities that own a level-2 sidebar (item.children).
        const firstNavChild = item.children?.find((c) => c.type !== 'divider');
        const targetPath = item.defaultPath || item.path || firstNavChild?.path;
        return (
            <ListItemButton
                key={item.key}
                data-rail-item
                ref={item.key === 'projects' ? workspaceRef : undefined}
                component={targetPath ? RouterLink : 'div'}
                to={targetPath}
                aria-current={isActiveItem ? 'page' : undefined}
                onClick={() => { if (item.key === 'projects') dismissWorkspaceTip(); onActivityClick(item); }}
                sx={activityItemSx({
                    ...railFocusSx,
                    '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                    ...(isActiveItem && navRowSelectedSx),
                })}
            >
                <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                    <Badge
                        color="warning"
                        variant="dot"
                        invisible={!item.attention}
                        title={item.attention}
                        aria-label={item.attention}
                    >
                        {item.icon}
                    </Badge>
                </ListItemIcon>
                <Typography variant="caption" title={item.label} sx={railLabelSx(isActiveItem)}>
                    {item.railLabel ?? item.label}
                </Typography>
            </ListItemButton>
        );
    };

    return (
        <Box
            sx={{ width: activityBarWidth, ...activityRailSx }}
        >
            {/* Expand handle — only when the Sidebar is collapsed. Sits at the
                logo divider's right end so it aligns with the collapse button in
                the Sidebar header (the two form a symmetric pair). */}
            {sidebarCollapsed && (
                <Tooltip title={t('layout.sidebar.expand')} placement="right" arrow>
                    <IconButton
                        onClick={toggleSidebar}
                        aria-label={t('layout.sidebar.expand')}
                        sx={activityExpandHandleSx}
                    >
                        <IconChevronRight sx={{ fontSize: 18 }} />
                    </IconButton>
                </Tooltip>
            )}
            {/* Logo */}
            <Box sx={activityLogoCellSx}>
                <Tooltip title={`Tingly-Box ${displayVersion(currentVersion)}`} placement="right" arrow>
                    <Box
                        component="a"
                        href="https://github.com/tingly-dev/tingly-box"
                        target="_blank"
                        rel="noopener noreferrer"
                        sx={activityLogoButtonSx}
                    >
                        <Box
                            component="img"
                            src="/assets/icon.svg"
                            alt="Tingly-Box"
                            sx={{ width: 36, height: 36, borderRadius: '50%' }}
                        />
                    </Box>
                </Tooltip>
            </Box>

            {/* Activity Icons */}
            <Box sx={activityIconsScrollSx} onKeyDown={onRailKeyDown(setOpen)}>
                {railBlocks(activityItems.filter((item) => !item.railHidden)).flatMap((block, index, blocks) => {
                    // A group is set off by a divider on each side; a plain
                    // item only when it asks for one (Credentials). Never two
                    // in a row, never one at the top.
                    const isGroup = (b?: typeof block) => !!b && (b.type === 'group' || !!b.item.sections?.length);
                    const first = block.type === 'group' ? block.items[0] : block.item;
                    const ruled = index > 0 && (isGroup(block) || isGroup(blocks[index - 1]) || !!first.railDivider);
                    const rule = ruled ? [railDivider(`rule-${first.key}`)] : [];
                    if (block.type === 'group') {
                        // Workspace: each member is a whole activity with its own sidebar.
                        const { group, items } = block;
                        const open = isOpen(group.key);
                        const hasProjects = items.some((item) => item.key === 'projects');
                        return [...rule, railGroup({
                            key: group.key, label: group.label, icon: group.icon, active: items.some((item) => item.key === activeActivity),
                            // The Projects tip points at the group while it is folded.
                            ref: !open && hasProjects ? workspaceRef : undefined,
                            rows: items.map((item) => {
                                const firstNavChild = item.children?.find((c) => c.type !== 'divider');
                                return memberRow({
                                    key: item.key, label: item.railLabel ?? item.label, title: item.label, childOf: group.key,
                                    to: item.defaultPath || item.path || firstNavChild?.path,
                                    active: activeActivity === item.key, attention: item.attention,
                                    ref: item.key === 'projects' ? workspaceRef : undefined,
                                    onClick: () => { if (item.key === 'projects') dismissWorkspaceTip(); onActivityClick(item); },
                                });
                            }),
                        })];
                    }
                    const item = block.item;
                    const isActiveItem = activeActivity === item.key;
                    if (item.sections?.length) {
                        // Gateway: one activity whose sections each open a page.
                        return [...rule, railGroup({
                            key: item.key, label: item.railLabel ?? item.label, title: item.label, icon: item.icon, active: isActiveItem,
                            rows: item.sections.map((section) => memberRow({
                                key: section.key, label: section.label, childOf: item.key, to: section.defaultPath,
                                active: isActiveItem && activeSection === section.key,
                                onClick: () => onSectionClick?.(item, section),
                            })),
                        })];
                    }
                    return [...rule, <React.Fragment key={item.key}>{itemButton(item)}</React.Fragment>];
                })}

                <CoachMark open={!workspaceTipDismissed && powerUpsTipDismissed && !tipsBlocked && !!workspaceEl?.isConnected} anchorEl={workspaceEl} title={t('layout.workspaceTip.title', { defaultValue: 'Meet Projects' })} text={t('layout.workspaceTip.text', { defaultValue: 'Organize projects, work in directories and connect IM chats in one place.' })} gotItLabel={t('layout.coachMarks.gotIt')} onDismiss={dismissWorkspaceTip} />
                <Divider sx={{ mx: 2, my: 0.75 }} />

                {/* Help — the onboarding front door now (replaces the old
                    standalone "Quick Add Provider" wand in this exact slot).
                    Opens the lightbulb Help page: a small, growing set of
                    easy-to-miss useful actions (desktop shortcut, browse &
                    connect providers, ...), not a single-purpose shortcut to
                    one flow. */}
                    <Tooltip title={t('layout.help', { defaultValue: 'Tips & Help' })} placement="right" arrow>
                        <ListItemButton
                            data-rail-item
                            component={RouterLink}
                            to="/help"
                            onClick={onStandaloneNavigate}
                            sx={activityItemSx({
                                '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                                ...(isHelpActive && navRowSelectedSx),
                            })}
                        >
                            <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                                <IconLightbulb sx={{ fontSize: 22 }} />
                            </ListItemIcon>
                            <Typography
                                variant="caption"
                                sx={{
                                    fontWeight: isHelpActive ? 600 : 400,
                                    color: 'inherit',
                                    textAlign: 'center',
                                    lineHeight: 1.2,
                                }}
                            >
                                {t('layout.helpShort', { defaultValue: 'Help' })}
                            </Typography>
                        </ListItemButton>
                    </Tooltip>

                {/* Star — the one place the app asks for a GitHub star: an
                    always-there rail item under Help, instead of a banner over
                    every agent page plus a link in the sidebar footer. A link
                    out, so it never takes the "active" look. */}
                <Tooltip title={t('layout.githubStar.text')} placement="right" arrow>
                    <ListItemButton
                        component="a"
                        href={REPO_URL}
                        target="_blank"
                        rel="noopener noreferrer"
                        aria-label={t('layout.githubStar.cta')}
                        sx={activityItemSx({
                            '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                        })}
                    >
                        <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                            <IconStar sx={{ fontSize: 22 }} />
                        </ListItemIcon>
                        <Typography
                            variant="caption"
                            sx={{ color: 'inherit', textAlign: 'center', lineHeight: 1.2 }}
                        >
                            {t('layout.githubStar.short')}
                        </Typography>
                    </ListItemButton>
                </Tooltip>

                <QuotaMenu onNavigate={onStandaloneNavigate} />

                {MockProfileSwitch && <Suspense fallback={null}><MockProfileSwitch /></Suspense>}

            </Box>

            {/* Gateway unreachable — docked in the rail instead of floating
                over the page (FloatingStatusIndicators keeps that role on
                mobile, where the rail lives in a drawer). */}
            {showDisconnected && (
                <Box sx={activityBottomClusterSx}>
                    <Tooltip
                        title={t('layout.activityBar.disconnected')}
                        placement="right"
                        arrow
                    >
                        <ListItemButton
                            onClick={showDisconnectDialog}
                            aria-label={t('layout.activityBar.disconnected')}
                            sx={activityBottomItemSx({ color: 'error.main', '&:hover': { bgcolor: 'action.hover', color: 'error.dark' } })}
                        >
                            <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                                <IconAlertCircle sx={{ fontSize: 22 }} />
                            </ListItemIcon>
                            <Typography variant="caption" sx={{ color: 'inherit', textAlign: 'center', lineHeight: 1.1, fontSize: fontSizes.micro }}>
                                {t('layout.activityBar.offline')}
                            </Typography>
                        </ListItemButton>
                    </Tooltip>
                </Box>
            )}

            {/* Bottom: User icon */}
            <Box
                sx={{
                    py: 0.5,
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'center',
                    justifyContent: 'center',
                    flexShrink: 0,
                    gap: 0.5,
                    height: footerHeight,
                }}
            >
                {/* Preferences: language, theme, Power-ups, feedback, version */}
                <Tooltip title={t('layout.activityBar.preferences')} placement="right" arrow>
                    <ListItemButton
                        ref={userButtonRef}
                        data-settings-anchor
                        onClick={(e) => {
                            setPreferencesAnchorEl(e.currentTarget);
                            dismissPowerUpsTip();
                        }}
                        aria-label={t('layout.activityBar.preferences')}
                        sx={activityItemSx({
                            width: '100%',
                            '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                            // On a System page the gear is the lit rail item.
                            ...(activeActivity === 'system' && navRowSelectedSx),
                        })}
                    >
                        <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                            <IconSettings sx={{ fontSize: 22 }} />
                        </ListItemIcon>
                    </ListItemButton>
                </Tooltip>
                <PreferencesMenu anchorEl={preferencesAnchorEl} onClose={() => setPreferencesAnchorEl(null)} />
                <CoachMark
                    open={!powerUpsTipDismissed && !tipsBlocked && !preferencesAnchorEl && !!userButtonEl?.isConnected}
                    anchorEl={userButtonEl}
                    align="bottom"
                    title={t('layout.coachMarks.powerUps.title')}
                    text={t('layout.coachMarks.powerUps.text')}
                    gotItLabel={t('layout.coachMarks.gotIt')}
                    onDismiss={dismissPowerUpsTip}
                />
            </Box>
        </Box>
    );
};

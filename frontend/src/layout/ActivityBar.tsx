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
    activitySectionItemSx,
    activitySectionsSx,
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

const neverOpen = () => false;

interface ActivityBarProps {
    activityItems: ActivityItem[];
    activeActivity: string;
    onActivityClick: (item: ActivityItem) => void;
    /** The open page's section of an expandable item (Gateway → Agent, Team, …). */
    activeSection?: string;
    onSectionClick?: (item: ActivityItem, section: RailSection) => void;
    /** Which expandable item is open (one at a time; railSections.useRailOpen). */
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
    isOpen = neverOpen,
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
                {activityItems.filter((item) => !item.railHidden).map((item) => {
                    const isActiveItem = activeActivity === item.key;
                    if (item.sections?.length) {
                        // Expands in place: the item toggles its sections, and
                        // each section opens a page. While folded over the open
                        // page, the item itself takes the selected look.
                        const open = isOpen(item.key);
                        const groupId = `rail-sections-${item.key}`;
                        return (
                            <Box key={item.key}>
                                <ListItemButton
                                    data-rail-item
                                    data-rail-parent={item.key}
                                    aria-expanded={open}
                                    aria-controls={groupId}
                                    title={item.label}
                                    onClick={() => setOpen?.(item.key, !open)}
                                    sx={activityItemSx({
                                        ...railFocusSx,
                                        '&:hover': { bgcolor: 'action.hover', color: 'primary.main' },
                                        ...(isActiveItem && !open && navRowSelectedSx),
                                        ...(isActiveItem && open && { color: 'text.primary' }),
                                    })}
                                >
                                    {/* The arrow is the item's icon and its fold state at once
                                        (right: folded, down: open). Other surfaces (phone tabs,
                                        More) keep item.icon. */}
                                    <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                                        <Badge color="warning" variant="dot" invisible={!item.attention} title={item.attention} aria-label={item.attention}>
                                            <IconExpandMore aria-hidden sx={{ fontSize: 22, transition: 'transform 0.15s', transform: open ? 'none' : 'rotate(-90deg)' }} />
                                        </Badge>
                                    </ListItemIcon>
                                    <Typography variant="caption" sx={{ fontWeight: isActiveItem ? 600 : 400, color: 'inherit', textAlign: 'center', lineHeight: 1.2, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                        {item.railLabel ?? item.label}
                                    </Typography>
                                </ListItemButton>
                                <Collapse in={open} timeout={150} unmountOnExit>
                                    <Box id={groupId} role="group" aria-label={item.label} sx={activitySectionsSx}>
                                        {item.sections.map((section) => {
                                            const active = isActiveItem && activeSection === section.key;
                                            return (
                                                <ListItemButton
                                                    key={section.key}
                                                    data-rail-item
                                                    data-rail-child={item.key}
                                                    component={RouterLink}
                                                    to={section.defaultPath}
                                                    title={section.label}
                                                    aria-current={active ? 'page' : undefined}
                                                    onClick={() => onSectionClick?.(item, section)}
                                                    sx={activitySectionItemSx({
                                                        ...railFocusSx,
                                                        '&:hover': { bgcolor: 'action.selected', color: 'primary.main' },
                                                        ...(active && navRowSelectedSx),
                                                    })}
                                                >
                                                    <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                                                        {section.icon}
                                                    </ListItemIcon>
                                                    <Typography variant="caption" sx={{ fontWeight: active ? 600 : 400, color: 'inherit', lineHeight: 1.2, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                                        {section.label}
                                                    </Typography>
                                                </ListItemButton>
                                            );
                                        })}
                                    </Box>
                                </Collapse>
                            </Box>
                        );
                    }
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
                            <Typography
                                variant="caption"
                                title={item.label}
                                sx={{
                                    fontWeight: isActiveItem ? 600 : 400,
                                    color: 'inherit',
                                    textAlign: 'center',
                                    lineHeight: 1.2,
                                    maxWidth: '100%',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    whiteSpace: 'nowrap',
                                }}
                            >
                                {item.railLabel ?? item.label}
                            </Typography>
                        </ListItemButton>
                    );
                })}

                <CoachMark open={!workspaceTipDismissed && powerUpsTipDismissed && !tipsBlocked && !!workspaceEl?.isConnected} anchorEl={workspaceEl} title={t('layout.workspaceTip.title', { defaultValue: 'Meet Projects' })} text={t('layout.workspaceTip.text', { defaultValue: 'Organize projects, work in directories and connect IM chats in one place.' })} gotItLabel={t('layout.coachMarks.gotIt')} onDismiss={dismissWorkspaceTip} />
                <Divider sx={{ mx: 2, my: 1 }} />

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

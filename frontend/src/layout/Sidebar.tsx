import { Info as IconInfoCircle, Pin as IconPin, PinFilled as IconPinFilled, Visibility as IconVisibility, VisibilityOff as IconVisibilityOff } from '@/components/icons';
import {
    Box,
    Button,
    Checkbox,
    Divider,
    FormControlLabel,
    IconButton,
    List,
    ListItem,
    ListItemButton,
    ListItemIcon,
    ListItemText,
    Popover,
    Stack,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import React, { lazy, Suspense, useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink, useLocation, useNavigate } from 'react-router-dom';
import { api } from '@/services/api';
import { useProfileContext } from '@/contexts/ProfileContext';
import { useTeamContext } from '@/contexts/TeamContext';
import { teamPath } from '@/utils/team';
import { useNotify } from '@/hooks/useNotify';
import { useVersion } from '@/contexts/VersionContext';
import { displayVersion } from '@/utils/version';
import { sidebarWidth } from './constants';
import {
    NAV_ROW_SX,
    navRowSelectedSx,
    navRowTextSlotProps,
    sidebarContainerSx,
    sidebarHeaderSx,
    sidebarListScrollSx,
} from './styles';
import { ExperimentalLabel } from './ExperimentalLabel';
import { GatewayHeading, useGatewayGroups } from './GatewayGroups';
import { GroupedNav, hasGroupHeaders } from './GroupedNav';
import type { NavItem } from './types';
import { VersionDisplay } from '@/components/VersionDisplay';
// Opened from the version line only: its own chunk, fetched on first open.
const UpdatePanelDialog = lazy(() => import('@/components/UpdatePanelDialog'));
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';


// Shared sizing for the sidebar's nav-style rows now lives in ./styles
// (NAV_ROW_SX / navRowTextSlotProps), so every row is the same height whether
// or not it carries a subtitle.

interface SidebarProps {
    sidebarItems: NavItem[];
    /** A custom body in place of the rows (ActivityItem.sidebar). */
    body?: (onNavigate: () => void) => React.ReactNode;
    activeActivityLabel: string;
    onClose: () => void;
    headerAction?: React.ReactNode;
    /** Edit mode: hidden rows are listed (dimmed) and every hideable row gets a visibility toggle. */
    editing?: boolean;
    onToggleHidden?: (id: string) => void;
    /** Hover a pinnable row to pin it to the top of the list (outside edit mode). */
    onTogglePinned?: (id: string) => void;
    /** Off for a rail section's sidebar: its groups show flat, split by plain dividers, with no foldable headings. */
    groupHeadings?: boolean;
}

export const Sidebar: React.FC<SidebarProps> = ({ sidebarItems, body, activeActivityLabel, onClose, headerAction, editing = false, onToggleHidden, onTogglePinned, groupHeadings = true }) => {
    const { t } = useTranslation();
    const location = useLocation();
    const navigate = useNavigate();
    const notify = useNotify();
    const { refresh } = useProfileContext();
    const { refresh: refreshTeams } = useTeamContext();
    const { currentVersion } = useVersion();

    const [addProfileAnchorEl, setAddProfileAnchorEl] = useState<HTMLElement | null>(null);
    const [newProfileName, setNewProfileName] = useState('');
    const [isCreating, setIsCreating] = useState(false);
    const [copyDefault, setCopyDefault] = useState(true);
    const [profileHowAnchorEl, setProfileHowAnchorEl] = useState<HTMLElement | null>(null);
    const [updatePanelOpen, setUpdatePanelOpen] = useState(false);
    // Mounted from the first open on, so closing still plays the exit transition.
    const [updatePanelUsed, setUpdatePanelUsed] = useState(false);
    if (updatePanelOpen && !updatePanelUsed) setUpdatePanelUsed(true);
    const addProfileInputRef = useRef<HTMLInputElement>(null);
    const [addTeamAnchorEl, setAddTeamAnchorEl] = useState<HTMLElement | null>(null);
    const [newTeamName, setNewTeamName] = useState('');
    const addTeamInputRef = useRef<HTMLInputElement>(null);

    const current = sidebarItems.find(item => item.type !== 'divider' && (item.match ? item.match(location.pathname) : location.pathname === item.path));
    const groups = useGatewayGroups(current?.type !== 'divider' ? current?.group : undefined, editing);

    const handleAddProfileClick = useCallback((e: React.MouseEvent<HTMLElement>) => {
        setAddProfileAnchorEl(e.currentTarget);
        setNewProfileName('');
        setTimeout(() => addProfileInputRef.current?.focus(), 100);
    }, []);

    const handleAddProfileClose = useCallback(() => {
        setAddProfileAnchorEl(null);
        setNewProfileName('');
    }, []);

    const handleCreateProfile = useCallback(async () => {
        if (!newProfileName.trim()) return;
        try {
            setIsCreating(true);
            // Ticked (the default): a copy of Default's rules and plugins, so the
            // profile answers on its first launch. Unticked: an empty model rule.
            const result = copyDefault
                ? await api.duplicateProfile('claude_code', 'default', newProfileName.trim())
                : await api.createProfile('claude_code', newProfileName.trim());
            if (result.success) {
                handleAddProfileClose();
                refresh();
                // Land on the new profile with its Setup Guide open.
                if (result.data?.id) navigate(`/agent/claude_code/profile/${result.data.id}?guide=1`);
            } else {
                notify.error(result.error || t('claudeCode.profile.createFailed'));
            }
        } catch {
            notify.error(t('claudeCode.profile.createFailed'));
        } finally {
            setIsCreating(false);
        }
    }, [newProfileName, copyDefault, navigate, notify, t, refresh, handleAddProfileClose]);

    const handleAddTeamClick = useCallback((e: React.MouseEvent<HTMLElement>) => {
        setAddTeamAnchorEl(e.currentTarget);
        setNewTeamName('');
        setTimeout(() => addTeamInputRef.current?.focus(), 100);
    }, []);

    const handleAddTeamClose = useCallback(() => {
        setAddTeamAnchorEl(null);
        setNewTeamName('');
    }, []);

    const [isCreatingTeam, setIsCreatingTeam] = useState(false);

    const handleCreateTeam = useCallback(async () => {
        if (!newTeamName.trim()) return;
        setIsCreatingTeam(true);
        const result = await api.createTeam({name: newTeamName.trim()});
        setIsCreatingTeam(false);
        if (!result.success) {
            notify.error(result.error?.message || t('teams.saveFailed'));
            return;
        }
        handleAddTeamClose();
        await refreshTeams();
        navigate(teamPath(result.data));
        onClose();
    }, [newTeamName, notify, t, handleAddTeamClose, refreshTeams, navigate, onClose]);

    return (
        <Box
            sx={{ width: sidebarWidth, ...sidebarContainerSx }}
        >
            {/* Header */}
            <Box sx={sidebarHeaderSx}>
                <Typography variant="body2" sx={{ color: 'text.primary', fontWeight: 600 }}>
                    {activeActivityLabel}
                </Typography>
                {headerAction}
            </Box>
            {/* Nav Items */}
            {body ? <Box sx={sidebarListScrollSx}>{body(onClose)}</Box> : hasGroupHeaders(sidebarItems) ? (
                <Box sx={sidebarListScrollSx}><GroupedNav items={sidebarItems} current={current} onClose={onClose} /></Box>
            ) : (
            <List sx={sidebarListScrollSx}>
                {sidebarItems.map((item, index) => {
                    if (item.type === 'divider') {
                        const next = sidebarItems[index + 1];
                        const previous = sidebarItems[index - 1];
                        if (groupHeadings && next?.type !== 'divider' && next?.group) {
                            // Only the pinned block gets a rule; groups have their own headings.
                            if (previous?.type === 'divider' || !previous?.pinned) return null;
                            return <Divider key="pins" sx={{ mx: 2, my: 0.75 }} />;
                        }
                        return <Divider key={`divider-${index}`} sx={{ mx: 2, my: 1 }} />;
                    }

                    const group = item.group;
                    const gatewayRow = !!group || item.pinned;
                    const heading = groupHeadings && group && (index === 0 || sidebarItems[index - 1].type === 'divider')
                        ? <GatewayHeading key={group} group={group} state={groups} /> : null;
                    if (groupHeadings && group && !groups.isOpen(group)) {
                        return heading && <React.Fragment key={item.path}>{heading}</React.Fragment>;
                    }

                    const isAddProfile = item.path === '#add-profile';
                    const isAddTeam = item.path === '#add-team';
                    const isAddAction = isAddProfile || isAddTeam;
                    const active = !isAddAction && current === item;

                    const toggleable = editing && item.hideId && onToggleHidden;
                    const pinnable = !editing && !!item.pinId && !!onTogglePinned;
                    const button = (
                        <ListItem
                            disablePadding
                            sx={{
                                opacity: editing && item.hidden ? 0.5 : 1,
                                ...(gatewayRow && {
                                    '& .MuiListItemSecondaryAction-root': { right: 12 },
                                    ...(toggleable && { '&& > .MuiListItemButton-root': { pr: 4.25 } }),
                                }),
                                // The pin shows only on hover / keyboard focus; pinned rows already sit in their own group up top.
                                '& .pin-btn': { opacity: 0, transition: 'opacity 0.12s' },
                                '&:hover .pin-btn, & .pin-btn:focus-visible': { opacity: 1 },
                                // Room for the pin only while it is showing, so names keep their width.
                                ...(pinnable && {
                                    '&& > .MuiListItemButton-root': { pr: 1.5 },
                                    '&&:hover > .MuiListItemButton-root, &&:focus-within > .MuiListItemButton-root': { pr: 5 },
                                }),
                            }}
                            secondaryAction={isAddProfile && !editing ? (
                                // Cold start: "profile" means nothing yet. The info icon opens how to use one.
                                <Tooltip title={t('layout.sidebar.profileHowTooltip')} placement="right" arrow>
                                    <IconButton
                                        size="small"
                                        edge="end"
                                        onClick={(e) => setProfileHowAnchorEl(e.currentTarget)}
                                        aria-label={t('layout.sidebar.profileHowTooltip')}
                                        sx={{ color: 'text.secondary', mr: 0.5 }}
                                    >
                                        <IconInfoCircle sx={{ fontSize: 16 }} />
                                    </IconButton>
                                </Tooltip>
                            ) : pinnable ? (
                                <Tooltip title={item.pinned ? t('layout.sidebar.unpin') : t('layout.sidebar.pinToTop')} placement="right" arrow>
                                    <IconButton
                                        className="pin-btn"
                                        size="small"
                                        edge="end"
                                        onClick={() => onTogglePinned!(item.pinId!)}
                                        aria-label={item.pinned ? t('layout.sidebar.unpin') : t('layout.sidebar.pinToTop')}
                                        aria-pressed={!!item.pinned}
                                        sx={{ color: active ? 'primary.contrastText' : 'text.secondary', mr: 0.5 }}
                                    >
                                        {item.pinned ? <IconPinFilled sx={{ fontSize: 16 }} /> : <IconPin sx={{ fontSize: 16 }} />}
                                    </IconButton>
                                </Tooltip>
                            ) : toggleable ? (
                                <Tooltip title={item.hidden ? t('scenarioOverview.showInSidebar') : t('scenarioOverview.hideFromSidebar')} placement="right" arrow>
                                    <IconButton
                                        size="small"
                                        edge="end"
                                        onClick={() => onToggleHidden(item.hideId!)}
                                        aria-label={item.hidden ? t('scenarioOverview.showInSidebar') : t('scenarioOverview.hideFromSidebar')}
                                        sx={{ color: active ? 'primary.contrastText' : 'text.secondary', mr: 0.5 }}
                                    >
                                        {item.hidden ? <IconVisibilityOff sx={{ fontSize: 18 }} /> : <IconVisibility sx={{ fontSize: 18 }} />}
                                    </IconButton>
                                </Tooltip>
                            ) : undefined}
                        >
                            <ListItemButton
                                aria-current={active ? 'page' : undefined}
                                {...(isAddAction
                                    ? { onClick: isAddProfile ? handleAddProfileClick : handleAddTeamClick }
                                    : { component: RouterLink, to: item.path, onClick: onClose }
                                )}
                                sx={{
                                    ...NAV_ROW_SX,
                                    ...(gatewayRow && { minHeight: item.subtitle ? 50 : 44, pl: 2.5, pr: 1.25, py: 0.5 }),
                                    color: 'text.secondary',
                                    position: 'relative',
                                    '&:hover': { backgroundColor: 'action.hover', color: 'text.primary' },
                                    ...(active && navRowSelectedSx),
                                }}
                            >
                                {item.icon && (
                                    <ListItemIcon sx={{ minWidth: gatewayRow ? 26 : 32, color: 'inherit', '& svg': { fontSize: 20 } }}>
                                        {item.icon}
                                    </ListItemIcon>
                                )}
                                <ListItemText
                                    primary={item.experimental ? <ExperimentalLabel label={item.label} selected={active} /> : item.label}
                                    secondary={item.subtitle}
                                    slotProps={navRowTextSlotProps(active)}
                                    sx={{ minWidth: 0, ...(gatewayRow && { my: 0.25 }) }}
                                />
                                {item.count && (
                                    <Tooltip title={item.count.title} placement="right">
                                        <Typography
                                            component="span"
                                            variant="caption"
                                            sx={{
                                                flexShrink: 0,
                                                ml: 1,
                                                fontVariantNumeric: 'tabular-nums',
                                                color: active ? overlay.onDark.textSoft : 'text.secondary',
                                            }}
                                        >
                                            {item.count.value}
                                        </Typography>
                                    </Tooltip>
                                )}
                                {item.tooltip && (
                                    <IconInfoCircle
                                        sx={{
                                            fontSize: 13,
                                            flexShrink: 0,
                                            ml: '4px',
                                            opacity: active ? 0.6 : 0.35,
                                        }}
                                    />
                                )}
                            </ListItemButton>
                        </ListItem>
                    );

                    return (
                        <React.Fragment key={item.path}>
                            {heading}
                            {isAddProfile ? (
                                // The info icon explains profiles; no second tooltip on the row.
                                button
                            ) : isAddTeam ? (
                                <Tooltip title={t('layout.sidebar.createTeamTooltip')} arrow placement="right">
                                    {button}
                                </Tooltip>
                            ) : item.hint && !editing ? (
                                <Tooltip
                                    title={item.hint}
                                    arrow
                                    placement="right"
                                    enterDelay={800}
                                    enterNextDelay={800}
                                    slotProps={{ tooltip: { sx: { maxWidth: 280 } } }}
                                >
                                    {button}
                                </Tooltip>
                            ) : item.tooltip ? (
                                <Tooltip
                                    title={item.tooltip}
                                    arrow
                                    placement="right"
                                    enterDelay={600}
                                    enterNextDelay={600}
                                    slotProps={{ tooltip: { sx: { maxWidth: 320 } } }}
                                >
                                    {button}
                                </Tooltip>
                            ) : button}
                        </React.Fragment>
                    );
                })}
            </List>
            )}
            {/* How profiles work: opened from the info icon beside "New profile". */}
            <Popover
                open={Boolean(profileHowAnchorEl)}
                anchorEl={profileHowAnchorEl}
                onClose={() => setProfileHowAnchorEl(null)}
                anchorOrigin={{ vertical: 'top', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
                slotProps={{ paper: { sx: { p: 2, width: 360, mt: -0.5 } } }}
            >
                <Typography variant="subtitle2" sx={{ mb: 0.5, fontWeight: 600 }}>
                    {t('layout.sidebar.profileHowTitle')}
                </Typography>
                <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
                    {t('layout.sidebar.profileHowLead')}
                </Typography>
                <Stack spacing={1} sx={{ mb: 1.5 }}>
                    {[
                        t('layout.sidebar.profileHowStep1'),
                        t('layout.sidebar.profileHowStep2'),
                    ].map((text, i) => (
                        <Box key={i} sx={{ display: 'flex', gap: 1 }}>
                            <Typography variant="body2" color="text.secondary" sx={{ width: 14, flexShrink: 0 }}>{i + 1}.</Typography>
                            <Typography variant="body2">{text}</Typography>
                        </Box>
                    ))}
                    <Box sx={{ display: 'flex', gap: 1 }}>
                        <Typography variant="body2" color="text.secondary" sx={{ width: 14, flexShrink: 0 }}>3.</Typography>
                        <Box sx={{ minWidth: 0 }}>
                            <Typography variant="body2">{t('layout.sidebar.profileHowStep3')}</Typography>
                            <Box sx={{ mt: 0.5, px: 1, py: 0.25, borderRadius: radius.card, bgcolor: 'action.hover' }}>
                                <Typography variant="body2" sx={{ fontFamily: fontMono, fontSize: fontSizes.md }}>tingly-box profile &lt;name&gt;</Typography>
                            </Box>
                            <Typography variant="body2" sx={{ mt: 0.5 }}>
                                {t('layout.sidebar.profileHowStep3b')}
                            </Typography>
                        </Box>
                    </Box>
                </Stack>
                <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                    {t('layout.sidebar.profileHowNote')}
                </Typography>
                <Box sx={{ mt: 1.5, display: 'flex', justifyContent: 'flex-end' }}>
                    <Button
                        size="small"
                        variant="contained"
                        onClick={() => { const anchor = profileHowAnchorEl; setProfileHowAnchorEl(null); if (anchor) { setAddProfileAnchorEl(anchor); setNewProfileName(''); } }}
                    >
                        {t('layout.addProfile')}
                    </Button>
                </Box>
            </Popover>
            {/* Add Profile Popover */}
            <Popover
                open={Boolean(addProfileAnchorEl)}
                anchorEl={addProfileAnchorEl}
                onClose={handleAddProfileClose}
                anchorOrigin={{ vertical: 'top', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
                slotProps={{ paper: { sx: { p: 2, width: 320, mt: -0.5 } } }}
            >
                <Typography variant="subtitle2" sx={{ mb: 0.5, fontWeight: 600 }}>{t('layout.sidebar.newProfile')}</Typography>
                <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
                    {t('layout.sidebar.newProfileHint')}
                </Typography>
                <TextField
                    inputRef={addProfileInputRef}
                    fullWidth
                    size="small"
                    placeholder={t('layout.sidebar.profileName')}
                    value={newProfileName}
                    onChange={(e) => setNewProfileName(e.target.value)}
                    onKeyDown={(e) => e.key === 'Enter' && handleCreateProfile()}
                    disabled={isCreating}
                />
                <FormControlLabel
                    sx={{ mt: 0.75, mr: 0 }}
                    control={<Checkbox size="small" checked={copyDefault} onChange={(_, v) => setCopyDefault(v)} />}
                    label={<Typography variant="body2">{t('layout.sidebar.copyDefaultRules')}</Typography>}
                />
                <Box sx={{ mt: 1.5, display: 'flex', justifyContent: 'flex-end', gap: 1 }}>
                    <Button size="small" onClick={handleAddProfileClose} disabled={isCreating}>{t('common.cancel')}</Button>
                    <Button size="small" variant="contained" onClick={handleCreateProfile} disabled={!newProfileName.trim() || isCreating}>
                        {t('common.add')}
                    </Button>
                </Box>
            </Popover>
            {/* Add Team Popover — mirrors profile creation at the layout level. */}
            <Popover
                open={Boolean(addTeamAnchorEl)}
                anchorEl={addTeamAnchorEl}
                onClose={handleAddTeamClose}
                anchorOrigin={{vertical: 'top', horizontal: 'right'}}
                transformOrigin={{vertical: 'top', horizontal: 'left'}}
                slotProps={{paper: {sx: {p: 2, width: 280, mt: -0.5}}}}
            >
                <Typography variant="subtitle2" sx={{mb: 1.5, fontWeight: 600}}>{t('layout.sidebar.newTeam')}</Typography>
                <Stack spacing={1.5}>
                    <TextField
                        inputRef={addTeamInputRef}
                        fullWidth
                        size="small"
                        label={t('teams.name')}
                        value={newTeamName}
                        onChange={(e) => setNewTeamName(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && void handleCreateTeam()}
                        disabled={isCreatingTeam}
                    />
                </Stack>
                <Box sx={{mt: 1.5, display: 'flex', justifyContent: 'flex-end', gap: 1}}>
                    <Button size="small" onClick={handleAddTeamClose} disabled={isCreatingTeam}>{t('common.cancel')}</Button>
                    <Button size="small" variant="contained" onClick={handleCreateTeam}
                            disabled={!newTeamName.trim() || isCreatingTeam}>
                        {t('common.add')}
                    </Button>
                </Box>
            </Popover>
            {/* App information stays at the bottom of the secondary navigation. */}
            <Box sx={{ px: 2, pb: 2, pt: 1, flexShrink: 0, minWidth: 0 }}>
                <Box sx={{ display: 'flex', justifyContent: 'center', mb: 0.5, minWidth: 0 }}>
                    <VersionDisplay onClick={() => setUpdatePanelOpen(true)}>
                        <Typography variant="body2" sx={{ color: 'text.secondary', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                            {displayVersion(currentVersion)}
                        </Typography>
                    </VersionDisplay>
                </Box>
                <Tooltip title={t('layout.sidebar.sloganTooltip')} placement="top" arrow>
                    <Typography variant="caption" sx={{ display: 'block', color: 'text.secondary', textAlign: 'center', cursor: 'default' }}>
                        {t('layout.slogan')}
                    </Typography>
                </Tooltip>
            </Box>
            {/* Update Panel Dialog */}
            {updatePanelUsed && (
                <Suspense fallback={null}>
                    <UpdatePanelDialog
                        open={updatePanelOpen}
                        onClose={() => setUpdatePanelOpen(false)}
                    />
                </Suspense>
            )}
        </Box>
    );
};

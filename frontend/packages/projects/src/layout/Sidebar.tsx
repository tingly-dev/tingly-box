import { useState, type DragEvent, type ReactNode } from 'react';
import { Badge, Box, Button, IconButton, List, ListItemButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip, Typography, useTheme } from '@mui/material';
import { NavLink, useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Add, Check, Folder, FolderOpen, Forum, MoreHoriz, Settings, SidebarCollapse } from '../components/icons';
import { BookmarksMenu } from '../components/BookmarksMenu';
import { useAppData } from '../contexts/AppDataContext';
import { useProjectList } from '../hooks/useProjectList';
import { folderName } from '../utils/format';
import { useThemeMode } from '../contexts/ThemeModeContext';
import { ChatActionsMenu } from '../components/ChatActionsMenu';
import type { Conversation } from '../client';
import { THEME_MODE_VALUES, ThemeModeIcon } from '../theme/modes';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { NAV_ROW_ICON_SX as navRowIconSx, SIDEBAR_WIDTH_WIDE, navCompactRowSx, navRowTextSlotProps } from '@tingly/ui/theme/nav';
import { endProjectDrag, startProjectDrag } from '../components/project/projectDrag';
import { splitIds } from '../utils/splitView';

// The wide variant: this app's sidebar carries the whole app (no rail beside it).
export const SIDEBAR_WIDTH = SIDEBAR_WIDTH_WIDE;

function Section({ title, children, end }: { title: string; children: ReactNode; end?: ReactNode }) {
    return (
        <Box sx={{ mt: 2 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', px: 2 }}>
                <Typography variant="caption" sx={{ flex: 1, color: 'text.secondary', fontWeight: 600 }}>{title}</Typography>
                {end}
            </Box>
            <List dense disablePadding sx={{ mt: 0.5 }}>{children}</List>
        </Box>
    );
}

function ChatRow({ chat, selected }: { chat: Conversation; selected: boolean }) {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    return (
        <>
            <ListItemButton
                component={NavLink}
                to={`/chat/${chat.id}`}
                sx={{ ...navCompactRowSx(selected), pr: 0.5, '& .row-menu': { opacity: anchor ? 1 : 0, color: 'inherit' }, '&:hover .row-menu, &:focus-within .row-menu': { opacity: 1 } }}
            >
                <ListItemText
                    primary={chat.title || t('chat.untitled')}
                    slotProps={navRowTextSlotProps(false)}
                />
                <IconButton
                    className="row-menu"
                    size="small"
                    aria-label={t('common.more')}
                    onClick={(e) => {
                        e.preventDefault();
                        e.stopPropagation();
                        setAnchor(e.currentTarget);
                    }}
                >
                    <MoreHoriz fontSize="inherit" />
                </IconButton>
            </ListItemButton>
            <ChatActionsMenu
                chat={chat}
                anchorEl={anchor}
                onClose={() => setAnchor(null)}
                onDeleted={() => {
                    if (selected) navigate('/chats');
                }}
            />
        </>
    );
}

export function Sidebar({ onCollapse, onNavigate }: { onCollapse?: () => void; onNavigate?: () => void }) {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    const location = useLocation();
    const theme = useTheme();
    const { recents, starredChats } = useAppData();
    // The shared project list (the same store the embedded sidebar reads), live over the all-projects stream.
    const { projects, folders } = useProjectList();
    const { mode, setMode } = useThemeMode();
    const [themeAnchor, setThemeAnchor] = useState<HTMLElement | null>(null);
    const starredIds = new Set(starredChats.map((c) => c.id));

    const nav = [
        { to: '/', label: t('nav.projects'), icon: <Folder /> },
        { to: '/folder', label: t('workdir.title'), icon: <FolderOpen /> },
        { to: '/chats', label: t('nav.chats'), icon: <Forum /> },
    ];
    // Starred first; waiting counts make the projects and folders that need the user stand out.
    const sideProjects = (projects ?? []).slice(0, 12);
    const sideFolders = (folders ?? []).slice(0, 12);
    // The other panes of a split are open too.
    const projectSelected = (id: string) => location.pathname === `/project/${id}` || (location.pathname.startsWith('/project/') && splitIds(new URLSearchParams(location.search)).includes(id));
    const folderScope = location.pathname === '/folder' ? new URLSearchParams(location.search).get('path') ?? '' : undefined;

    return (
        <Box
            onClick={(e) => {
                if ((e.target as HTMLElement).closest('a')) onNavigate?.();
            }}
            sx={{ width: SIDEBAR_WIDTH, height: '100%', display: 'flex', flexDirection: 'column', bgcolor: 'background.paper', borderRight: 1, borderColor: 'divider' }}
        >
            <Box sx={{ display: 'flex', alignItems: 'center', px: 2, pt: 1.5, pb: 1 }}>
                <Box component={NavLink} to="/" sx={{ display: 'flex', alignItems: 'center', gap: 1, textDecoration: 'none', color: 'text.primary', flex: 1 }}>
                    <Box component="img" src="/icon.svg" alt="" sx={{ width: 22, height: 22 }} />
                    <Typography sx={{ fontWeight: 600, fontSize: fontSizes.base }}>Tingly Project</Typography>
                </Box>
                {onCollapse && (
                    <Tooltip title={t('nav.collapse')}>
                        <IconButton size="small" onClick={onCollapse} aria-label={t('nav.collapse')}>
                            <SidebarCollapse fontSize="small" />
                        </IconButton>
                    </Tooltip>
                )}
            </Box>

            <Box sx={{ px: 1.5 }}>
                <Button
                    fullWidth
                    startIcon={<Add />}
                    onClick={() => {
                        navigate('/?new=1');
                        onNavigate?.();
                    }}
                    sx={{ justifyContent: 'flex-start', color: 'primary.main', fontWeight: 600, px: 1.25 }}
                >
                    {t('projects.new')}
                </Button>
            </Box>
            <List dense disablePadding sx={{ mt: 0.5 }}>
                {nav.map((n) => (
                    <ListItemButton key={n.to} component={NavLink} to={n.to} sx={navCompactRowSx(location.pathname === n.to)}>
                        <ListItemIcon sx={navRowIconSx}>{n.icon}</ListItemIcon>
                        <ListItemText primary={n.label} slotProps={navRowTextSlotProps(false)} />
                    </ListItemButton>
                ))}
            </List>

            <Box sx={{ flex: 1, overflowY: 'auto', pb: 2 }}>
                {(sideProjects.length > 0 || sideFolders.length > 0) && (
                    <Section title={t('nav.projects')} end={<BookmarksMenu />}>
                        {sideProjects.map((p) => (
                            <ListItemButton key={p.id} component={NavLink} to={`/project/${p.id}`}
                                // The other panes of a split are open too.
                                aria-current={projectSelected(p.id) ? 'page' : undefined}
                                // Dragged onto a project page, it opens beside it, one above the other.
                                onDragStart={(e: DragEvent) => startProjectDrag(e, { id: p.id, name: p.name })} onDragEnd={endProjectDrag}
                                sx={navCompactRowSx(projectSelected(p.id))}>
                                <ListItemIcon sx={navRowIconSx}>
                                    <Badge color="warning" variant="dot" invisible={p.threads.waiting + p.threads.failed === 0}><Folder /></Badge>
                                </ListItemIcon>
                                <ListItemText primary={p.name} slotProps={navRowTextSlotProps(false)} />
                                {p.threads.waiting + p.threads.failed > 0 && <Typography variant="caption" sx={{ fontWeight: 600, color: 'inherit' }}>{p.threads.waiting + p.threads.failed}</Typography>}
                            </ListItemButton>
                        ))}
                    </Section>
                )}
                {sideFolders.length > 0 && (
                    <Section title={t('workdir.title')} end={<BookmarksMenu workdirs />}>
                        {sideFolders.map((f) => {
                            const path = f.path ?? '';
                            return (
                                <ListItemButton key={f.id} component={NavLink} to={`/folder?path=${encodeURIComponent(path)}`} title={path} aria-current={folderScope === path ? 'page' : undefined} sx={navCompactRowSx(folderScope === path)}>
                                    <ListItemIcon sx={navRowIconSx}>
                                        <Badge color="warning" variant="dot" invisible={f.threads.waiting + f.threads.failed === 0}><FolderOpen /></Badge>
                                    </ListItemIcon>
                                    <ListItemText primary={folderName(path)} slotProps={navRowTextSlotProps(false)} />
                                    {f.threads.waiting + f.threads.failed > 0 && <Typography variant="caption" sx={{ fontWeight: 600, color: 'inherit' }}>{f.threads.waiting + f.threads.failed}</Typography>}
                                </ListItemButton>
                            );
                        })}
                    </Section>
                )}
                {(starredChats.length > 0 || recents.length > 0) && (
                    <Section title={t('nav.recentChats')}>
                        {starredChats.map((c) => <ChatRow key={c.id} chat={c} selected={location.pathname === `/chat/${c.id}`} />)}
                        {recents.filter((c) => !starredIds.has(c.id)).slice(0, 8).map((c) => (
                            <ChatRow key={c.id} chat={c} selected={location.pathname === `/chat/${c.id}`} />
                        ))}
                    </Section>
                )}
            </Box>

            <Box sx={{ display: 'flex', alignItems: 'center', px: 1, py: 1, borderTop: 1, borderColor: 'divider', gap: 0.5 }}>
                <ListItemButton component={NavLink} to="/settings" sx={{ ...navCompactRowSx(location.pathname === '/settings'), mx: 0, flex: 1 }}>
                    <ListItemIcon sx={navRowIconSx}><Settings /></ListItemIcon>
                    <ListItemText primary={t('nav.settings')} slotProps={navRowTextSlotProps(false)} />
                </ListItemButton>
                <Tooltip title={`${t('settings.theme')}: ${t(`theme.${mode}`)}`}>
                    <IconButton size="small" onClick={(e) => setThemeAnchor(e.currentTarget)} aria-label={t('settings.theme')} sx={{ color: theme.palette.text.secondary }}>
                        <ThemeModeIcon mode={mode} size={20} />
                    </IconButton>
                </Tooltip>
                <Menu anchorEl={themeAnchor} open={!!themeAnchor} onClose={() => setThemeAnchor(null)} anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}>
                    {THEME_MODE_VALUES.map((m) => (
                        <MenuItem key={m} selected={m === mode} onClick={() => { setMode(m); setThemeAnchor(null); }}>
                            <ListItemIcon><ThemeModeIcon mode={m} /></ListItemIcon>
                            <ListItemText>{t(`theme.${m}`)}</ListItemText>
                            {m === mode && <Check fontSize="small" sx={{ ml: 2, color: 'primary.main' }} />}
                        </MenuItem>
                    ))}
                </Menu>
            </Box>
        </Box>
    );
}

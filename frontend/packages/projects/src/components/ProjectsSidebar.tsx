import { useEffect, useId, useState, type DragEvent, type ReactNode } from 'react';
import { Box, Divider, IconButton, List, ListItemButton, ListItemIcon, ListItemText, Tooltip, Typography } from '@mui/material';
import { NAV_ROW_COMPACT_SX, navRowSelectedSx, navRowTextSlotProps } from '@tingly/ui/theme/nav';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { NavLink, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useProjectList } from '../hooks/useProjectList';
import { setProjectStarred } from '../hooks/projectListStore';
import { useNotify } from '../hooks/useNotify';
import { Add, ChatBubble, Folder, Pause, Settings, Stack, Star, StarBorder } from './icons';
import { useProjectsHost } from '../host/ProjectsHost';
import { NavTree } from './NavTree';
import { StatusDots } from './StatusDots';
import { endProjectDrag, startProjectDrag, type DraggedProject } from './workspace/projectDrag';
import { splitIds } from '../utils/splitView';

/** One row of a sidebar section: a place the user can open. */
export interface ProjectsSidebarRow {
    key: string;
    label: string;
    /** Hover text, e.g. a folder's full path. */
    title?: string;
    icon?: ReactNode;
    /** The second line: what waits here, where it is. */
    subtitle?: ReactNode;
    /** Router path the row opens. */
    to: string;
    selected?: boolean;
    /** Something here waits on the user: an amber dot before the icon. */
    attention?: boolean;
    /** Work runs here: a neutral dot beside it, shown with the amber one when both hold. */
    running?: boolean;
    /** Paused: the row dims until hovered and shows a pause mark instead of the dots. */
    paused?: boolean;
    /** Trailing content: a count, a status mark. */
    end?: ReactNode;
    /**
     * A star control, beside the row rather than in its link (a button cannot
     * sit inside an anchor). Hidden until the row is hovered or focused; a
     * starred row already shows the star as its icon.
     */
    pin?: { pinned: boolean; label: string; onToggle: () => void };
    /** A project row can be dragged onto a project page to show both, one above the other. */
    drag?: DraggedProject;
}

/** Paused reads quieter: the whole row dims, hovering wakes it back up. */
const PAUSED_ROW_SX = {
    opacity: 0.45,
    '&:hover': { opacity: 1 },
} as const;

/** Not drawn and not part of the link's name: the row's description (aria-describedby) points at it. */
const VISUALLY_HIDDEN = {
    position: 'absolute', width: 1, height: 1, p: 0, m: '-1px', overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap', border: 0,
} as const;

/** A titled group of rows. Hosts pass their own (e.g. Tingly Box's working folders). */
export interface ProjectsSidebarSection {
    key: string;
    title: string;
    /** Where the title links to: the section's overview page. */
    to?: string;
    /** A "+" next to the title. */
    action?: { label: string; onClick: () => void };
    /** A gear before the "+": the section's default settings. */
    settings?: { label: string; onClick: () => void };
    rows: ProjectsSidebarRow[];
    /** Shown when there are no rows. */
    empty?: ReactNode;
    /** Replaces the generic rows (the working folders draw a tree). */
    content?: ReactNode;
}

export interface ProjectsSidebarProps {
    /** List the user's projects (default true). Off when the host shows only its own sections. */
    showProjects?: boolean;
    /** List the working folders (default false): the saved ones and any folder with a session, with what waits there. */
    showWorkdirs?: boolean;
    /** Host sections, rendered after Projects and Workdirs. */
    sections?: ProjectsSidebarSection[];
    /** Show the IM entry at the top when the host has IM (default true). */
    showIm?: boolean;
    /**
     * How the host shows the IM entry, when its IM page is its own (Tingly
     * Box's bot page, which binds chats too): its label, icon and when it is
     * the open page. Where it leads is `paths.im`.
     */
    imRow?: Pick<ProjectsSidebarRow, 'label' | 'icon' | 'selected'>;
    /** Called after a row or link is followed (closes a host's mobile drawer). */
    onNavigate?: () => void;
}

/** How many IM bots the host has, for the sidebar's IM row; null until known or when there is no IM. */
function useImBotCount(enabled: boolean): number | null {
    const { im } = useProjectsHost();
    const [count, setCount] = useState<number | null>(null);
    useEffect(() => {
        if (!enabled || !im) return;
        let alive = true;
        im.listBots().then((b) => alive && setCount(b.length)).catch(() => {
            // The row still opens the IM view; it just has no count.
        });
        return () => {
            alive = false;
        };
    }, [enabled, im]);
    return count;
}

/** The header's buttons (gear, "+"): quiet until hovered. */
const HEADER_BUTTON_SX = { color: 'text.secondary', '&:hover': { color: 'primary.main' } } as const;

function SectionView({ section, onNavigate }: { section: ProjectsSidebarSection; onNavigate?: () => void }) {
    const { t } = useTranslation('projects');
    const baseId = useId();
    const title = (
        <Typography noWrap sx={{ flex: 1, fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary' }}>
            {section.title}
        </Typography>
    );
    return (
        <Box component="section" aria-label={section.title || undefined}>
            {section.title && <Box sx={{ display: 'flex', alignItems: 'center', pl: 3, pr: 1.5, minHeight: 32 }}>
                {section.to ? (
                    <Box component={NavLink} to={section.to} onClick={onNavigate} sx={{ flex: 1, minWidth: 0, display: 'flex', textDecoration: 'none', '&:hover .MuiTypography-root': { color: 'text.primary' } }}>
                        {title}
                    </Box>
                ) : title}
                {section.settings && (
                    <Tooltip title={section.settings.label}>
                        <IconButton size="small" aria-label={section.settings.label} onClick={section.settings.onClick} sx={HEADER_BUTTON_SX}>
                            <Settings sx={{ fontSize: 18 }} />
                        </IconButton>
                    </Tooltip>
                )}
                {section.action && (
                    <Tooltip title={section.action.label}>
                        <IconButton size="small" aria-label={section.action.label} onClick={section.action.onClick} sx={HEADER_BUTTON_SX}>
                            <Add sx={{ fontSize: 18 }} />
                        </IconButton>
                    </Tooltip>
                )}
            </Box>}
            <List disablePadding>
                {section.content}
                {section.rows.length === 0 && !section.content && section.empty && (
                    <Typography variant="body2" color="text.secondary" sx={{ px: 3, py: 1 }}>{section.empty}</Typography>
                )}
                {section.rows.map((row) => {
                    // Paused wins over the dots: its threads cannot be working, and
                    // what waits there cannot be answered until the project resumes.
                    const paused = !!row.paused;
                    const attention = !paused && row.attention;
                    const running = !paused && row.running;
                    // The dots in words: hover text, and the row's description for screen readers.
                    const status = [running && t('sidebar.statusRunning'), attention && t('sidebar.statusAttention')].filter(Boolean).join(' · ');
                    const statusId = `${baseId}-status-${row.key}`;
                    const icon = paused ? (
                        // The tip describes the pause mark; the row keeps its own name.
                        <Tooltip title={t('sidebar.pausedTip')} describeChild>
                            <Box component="span" sx={{ display: 'inline-flex' }}>{row.icon ?? <Folder />}</Box>
                        </Tooltip>
                    ) : row.icon ?? <Folder />;
                    return (
                    <Box
                        key={row.key}
                        sx={{
                            position: 'relative',
                            // The row's margin lives here so the pin's absolute right
                            // inset is measured from the row box, the same for every row.
                            mx: 1,
                            ...(row.pin && {
                                '&:hover .row-pin, &:focus-within .row-pin': { opacity: 1 },
                                // Touch screens have no hover: the control stays visible there.
                                '@media (hover: none)': { '& .row-pin': { opacity: 1 } },
                            }),
                        }}
                    >
                    <ListItemButton
                        component={NavLink}
                        to={row.to}
                        onClick={onNavigate}
                        title={row.title}
                        onDragStart={row.drag && ((e: DragEvent) => startProjectDrag(e, row.drag!))}
                        onDragEnd={row.drag && endProjectDrag}
                        aria-current={row.selected ? 'page' : undefined}
                        aria-describedby={status ? statusId : undefined}
                        sx={{
                            ...NAV_ROW_COMPACT_SX,
                            mx: 0,
                            pl: '10px',
                            color: 'text.secondary',
                            '&:hover': { backgroundColor: 'action.hover', color: 'text.primary' },
                            ...(row.selected && navRowSelectedSx),
                            '& .row-end, & .row-end *': row.selected ? { color: 'inherit' } : {},
                            ...(row.pin && { pr: 4 }),
                            ...(paused && PAUSED_ROW_SX),
                        }}
                    >
                        <ListItemIcon sx={{ minWidth: 36, color: 'inherit', display: 'inline-flex', alignItems: 'center', gap: 0.5, '& svg': { fontSize: 16 } }}>
                            {/* The status marks have their own slot left of the icon, two
                                dots wide whatever shows, so the icon and name never move.
                                The row's left padding gives it room: the icon sits where
                                it did with one dot. */}
                            <StatusDots
                                className="row-status-dot"
                                running={running}
                                attention={attention}
                                title={status || undefined}
                            />
                            {icon}
                        </ListItemIcon>
                        <ListItemText
                            primary={row.label}
                            secondary={row.subtitle}
                            slotProps={navRowTextSlotProps(!!row.selected)}
                            sx={{ minWidth: 0, my: 0 }}
                        />
                        {row.end != null && <Box className="row-end" sx={{ ml: 1, flexShrink: 0, display: 'flex', alignItems: 'center' }}>{row.end}</Box>}
                    </ListItemButton>
                    {/* Outside the link, so it is not part of its name or text. */}
                    {status && <Box component="span" id={statusId} aria-hidden sx={VISUALLY_HIDDEN}>{status}</Box>}
                    {row.pin && (
                        // A full-height slot centres the button on the row line
                        // whatever the row's height; only its opacity changes.
                        <Box
                            className="row-pin-slot"
                            sx={{ position: 'absolute', top: 0, bottom: 0, right: 4, display: 'flex', alignItems: 'center' }}
                        >
                            <Tooltip title={row.pin.label}>
                                <IconButton
                                    className="row-pin"
                                    size="small"
                                    aria-label={row.pin.label}
                                    aria-pressed={row.pin.pinned}
                                    onClick={row.pin.onToggle}
                                    sx={{
                                        opacity: 0,
                                        transition: 'opacity 120ms',
                                        color: row.selected ? 'inherit' : row.pin.pinned ? 'primary.main' : 'text.secondary',
                                        '&:focus-visible': { opacity: 1 },
                                        '& svg': { fontSize: 16 },
                                    }}
                                >
                                    {row.pin.pinned ? <Star /> : <StarBorder />}
                                </IconButton>
                            </Tooltip>
                        </Box>
                    )}
                    </Box>
                    );
                })}
            </List>
        </Box>
    );
}

const EMPTY_SECTIONS: NonNullable<ProjectsSidebarProps['sections']> = [];

/** The IM block at the sidebar's top; the Workspace home's enablement hint anchors here. */
export const IM_SIDEBAR_ANCHOR_ID = 'projects-sidebar-im';

/**
 * The Projects navigation: the user's projects and working folders, one flat
 * row each. Folders can expand to show their sessions, followed by
 * whatever sections the host adds. It knows nothing about the host; Tingly Box
 * passes its working folders in as a section.
 */
export function ProjectsSidebar({ showProjects = true, showWorkdirs = false, showIm = true, imRow, sections = EMPTY_SECTIONS, onNavigate }: ProjectsSidebarProps) {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    const location = useLocation();
    const { paths, im } = useProjectsHost();
    const botCount = useImBotCount(showIm && !!im);
    // One list serves both groups: Projects and Folders are its two types.
    const [revisions, setRevisions] = useState<Record<string, number>>({});
    const [reconnect, setReconnect] = useState(0);
    const { projects, folders } = useProjectList(showProjects || showWorkdirs, (ev) => {
        if (ev.type === 'thread') setRevisions((r) => ({ ...r, [ev.project_id]: (r[ev.project_id] ?? 0) + 1 }));
    }, () => setReconnect((n) => n + 1));
    const notify = useNotify();
    const [params] = useSearchParams();
    const scope = location.pathname === paths.folder().split('?')[0] ? params.get('path') ?? '' : undefined;
    const onProjectPage = !!projects?.some((p) => location.pathname === paths.project(p.id));

    // What waits on the user, and what works, each dots the row: both can show.
    const state = (p: { threads: { waiting: number; failed: number; working: number } }) => ({
        attention: p.threads.waiting + p.threads.failed > 0,
        running: p.threads.working > 0,
    });

    const projectSection: ProjectsSidebarSection | null = showProjects ? {
        key: 'projects',
        title: t('nav.projects'),
        to: paths.list,
        action: {
            label: t('projects.new'),
            onClick: () => {
                navigate(`${paths.list}?new=1`);
                onNavigate?.();
            },
        },
        settings: {
            label: t('projectDefaults.open'),
            onClick: () => {
                navigate(`${paths.list}?defaults=1`);
                onNavigate?.();
            },
        },
        // The row's star is the project's own (the project page's star):
        // starred projects lead the list, paused ones sink (useProjectList).
        rows: (projects ?? []).map((p) => ({
            key: p.id,
            label: p.name,
            title: p.name,
            // A paused project's icon is the pause mark itself, a starred one the
            // star — uncolored, like every row icon.
            icon: p.paused ? <Pause /> : p.starred ? <Star /> : <Stack />,
            to: paths.project(p.id),
            // The other panes of a split are open too.
            selected: location.pathname === paths.project(p.id) || (onProjectPage && splitIds(params).includes(p.id)),
            paused: p.paused,
            drag: { id: p.id, name: p.name },
            pin: {
                pinned: p.starred,
                label: p.starred ? t('common.unstar') : t('common.star'),
                onToggle: () => void setProjectStarred(p.id, !p.starred).catch((e: Error) => notify(e.message, 'error')),
            },
            ...state(p),
        })),
        empty: projects ? t('sidebar.noProjects') : undefined,
    } : null;

    const workdirSection: ProjectsSidebarSection | null = showWorkdirs ? {
        key: 'workdirs',
        title: t('workdir.title'),
        to: paths.folder(),
        action: {
            label: t('workdir.add'),
            onClick: () => {
                navigate(`${paths.folder()}${paths.folder().includes('?') ? '&' : '?'}add=1`);
                onNavigate?.();
            },
        },
        rows: [],
        content: folders?.length ? <NavTree items={folders} activeId={folders.find((f) => f.path === scope)?.id}
            openSession={scope === undefined ? null : params.get('session')} to={(f) => paths.folder(f.path ?? '')}
            onNavigate={onNavigate} revisions={revisions} reconnect={reconnect} /> : undefined,
        empty: folders ? t('sidebar.noWorkdirs') : undefined,
    } : null;

    // IM is configuration, not content (TEP #2143): one fixed row without a
    // header, first in the sidebar so it never scrolls out of reach.
    const imSection: ProjectsSidebarSection | null = showIm && im && paths.im ? {
        key: 'im',
        title: '',
        rows: [{
            key: 'im',
            label: imRow?.label ?? t('im.title'),
            icon: imRow?.icon ?? <ChatBubble />,
            end: botCount == null ? undefined : <Typography component="span" sx={{ fontSize: fontSizes.micro, color: 'text.disabled' }}>{t('im.bots', { count: botCount })}</Typography>,
            to: paths.im,
            selected: imRow?.selected ?? location.pathname === paths.im,
        }],
    } : null;

    return (
        <Box component="nav" aria-label={t('nav.projects')} sx={{ py: 1 }}>
            {imSection && (
                <Box id={IM_SIDEBAR_ANCHOR_ID}>
                    <SectionView section={imSection} onNavigate={onNavigate} />
                    <Divider sx={{ mx: 2, my: 1 }} />
                </Box>
            )}
            {[...(projectSection ? [projectSection] : []), ...(workdirSection ? [workdirSection] : []), ...sections].map((s, i) => (
                <Box key={s.key}>
                    {i > 0 && <Divider sx={{ mx: 2, my: 1 }} />}
                    <SectionView section={s} onNavigate={onNavigate} />
                </Box>
            ))}
        </Box>
    );
}

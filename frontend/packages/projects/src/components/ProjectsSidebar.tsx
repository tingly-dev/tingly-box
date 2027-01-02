import { groupHref, pickGroup } from '../utils/folderGroups';
import { useEffect, useId, useMemo, useState, type DragEvent, type ReactNode } from 'react';
import { Box, ButtonBase, Divider, IconButton, List, ListItemButton, ListItemIcon, ListItemText, Tooltip, Typography } from '@mui/material';
import { NAV_ROW_COMPACT_SX, navRowTextSlotProps, SIDEBAR_DIVIDER_SX, SIDEBAR_ROW_BOX_SX, sidebarRowSx } from '@tingly/ui/theme/nav';
import { SidebarGroupHeader, type SidebarGroupHeaderProps } from '@tingly/ui/components/SidebarGroupHeader';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { NavLink, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useProjectList } from '../hooks/useProjectList';
import { setProjectStarred } from '../hooks/projectListStore';
import { isLocal } from '../utils/hosts';
import { useNotify } from '../hooks/useNotify';
import { Add, ChatBubble, Folder, Pause, Stack, Star, StarBorder } from './icons';
import { readLocal, writeLocal } from '../utils/storage';
import { useProjectsHost } from '../host/ProjectsHost';
import { BookmarksMenu } from './BookmarksMenu';
import { NavTree } from './NavTree';
import { ICON_SLOT_SX, StatusDots, statusWords, VISUALLY_HIDDEN } from './StatusDots';
import { endProjectDrag, startProjectDrag, type DraggedProject } from './project/projectDrag';
import { splitIds } from '../utils/splitView';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';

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
    /** Quiet "· N" right after the name; it is the first thing to clip when the row is narrow. */
    count?: number;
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

/** Paused reads quieter: the row's ink drops to `text.disabled` (no opacity, so the
 *  selected fill and the star keep their colour); hovering restores it. */
const PAUSED_ROW_SX = {
    color: 'text.disabled',
    '&:hover': { color: 'text.primary' },
} as const;

/** A titled group of rows. Hosts pass their own (e.g. Tingly Box's working folders). */
export interface ProjectsSidebarSection {
    key: string;
    title: string;
    /** Where the title links to: the section's overview page. */
    to?: string;
    /** A "+" next to the title. */
    action?: { label: string; onClick: () => void };
    end?: ReactNode;
    /** A gear before the "+": the section's default settings. */
    settings?: { label: string; onClick: () => void };
    rows: ProjectsSidebarRow[];
    /** Shown when there are no rows. */
    empty?: ReactNode;
    /** Replaces the generic rows (the working folders draw a tree). */
    content?: ReactNode;
    /**
     * Expandable groups under the section title, each with its own header
     * (the host's remote hosts: "Remote · build-server"). A group remembers
     * whether it is open, per browser, like a working folder.
     */
    groups?: ProjectsSidebarGroup[];
}

/** One expandable group inside a section: a header line and the rows under it. */
export interface ProjectsSidebarGroup {
    key: string;
    title: string;
    /** Hover text, e.g. the host's SSH address. */
    hint?: string;
    /** Where the header's name links to. */
    to?: string;
    /** The page open is this group's. */
    selected?: boolean;
    start?: ReactNode;
    foldAtEnd?: boolean;
    /** Right of the title: a count, a status mark. */
    end?: ReactNode;
    /** A "+" beside the header, after `end`. */
    action?: { label: string; onClick: () => void };
    /** Storage key for the fold state; the group starts open (or folded when
     *  it is not the open page only if the host asked with `startFolded`). */
    foldKey?: string;
    /** Start folded when nothing is remembered; default open. */
    startFolded?: boolean;
    rows: ProjectsSidebarRow[];
    /** A row shown under the header when there are no rows: the way to add one. */
    emptyAction?: { label: string; onClick: () => void; icon?: ReactNode };
    /** Shown when there are no rows and no `emptyAction`. */
    empty?: ReactNode;
    /**
     * Live rows from a backend (a connected remote host): the chosen projects
     * and folders, read from that backend's project list, with the same status
     * dots as local rows and folders that unfold into their sessions. Replaces
     * `rows` while given; `rows` is what shows without it (the host offline).
     */
    live?: SidebarLiveGroup;
}

/** One chosen place of a live group: a project or a working folder. */
export interface SidebarChoice {
    id: string;
    name: string;
    type?: 'project' | 'folder';
    path?: string;
}

/**
 * What a live group lists and where its rows lead. The rows are the server's
 * merged project list (a remote host's projects are in it as `<host>~<id>`,
 * .design/remote-hosts.md D14), so `chosen` names them by those ids.
 */
export interface SidebarLiveGroup {
    chosen: SidebarChoice[];
    projectTo: (id: string) => string;
    /** A folder page link; `id` names the workdir group (two groups can share a path). */
    folderTo: (path: string, id?: string) => string;
    /** The project whose page is open. */
    selectedProject?: string;
    /** The folder whose page is open, its group when the URL names one, and its open session. */
    openFolder?: string;
    openGroup?: string;
    openSession?: string | null;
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

/** One row: shared by sections and groups so a host's rows look like local ones. */
function SidebarRow({ row, onNavigate }: { row: ProjectsSidebarRow; onNavigate?: () => void }) {
    const { t } = useTranslation('projects');
    const baseId = useId();
    // Paused wins over the dots: its threads cannot be working, and
    // what waits there cannot be answered until the project resumes.
    const paused = !!row.paused;
    const attention = !paused && row.attention;
    const running = !paused && row.running;
    // The dots in words: hover text, and the row's description for screen readers.
    const status = statusWords(t, running, attention);
    const statusId = `${baseId}-status-${row.key}`;
    const icon = paused ? (
        // The tip describes the pause mark; the row keeps its own name.
        <Tooltip title={t('sidebar.pausedTip')} describeChild>
            <Box component="span" sx={{ display: 'inline-flex' }}>{row.icon ?? <Folder />}</Box>
        </Tooltip>
    ) : row.icon ?? <Folder />;
    return (
        <Box
            sx={{
                // The row's margin lives here so the pin's absolute right
                // inset is measured from the row box, the same for every row.
                ...SIDEBAR_ROW_BOX_SX,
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
                ...sidebarRowSx(!!row.selected),
                '& .row-end, & .row-end *': row.selected ? { color: 'inherit' } : {},
                ...(row.pin && { pr: 4 }),
                ...(paused && !row.selected && PAUSED_ROW_SX),
            }}
        >
            <ListItemIcon sx={{ ...ICON_SLOT_SX, color: 'inherit' }}>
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
                primary={row.count == null ? row.label : <>{row.label}<Box component="span" sx={{ color: 'text.disabled', ml: 0.75 }}>· {row.count}</Box></>}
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
                            transition: transition('opacity'),
                            color: row.selected ? 'inherit' : row.pin.pinned ? 'primary.main' : 'text.secondary',
                            '&:focus-visible': { opacity: 1 },
                            '& svg': { fontSize: iconSize.sm },
                        }}
                    >
                        {row.pin.pinned ? <Star /> : <StarBorder />}
                    </IconButton>
                </Tooltip>
            </Box>
        )}
        </Box>
    );
}

/** A header line: a section's title, or a group's foldable header. One
 *  component, shared with Tingly Box's grouped sidebars (@tingly/ui). */
function GroupHeader(props: Omit<SidebarGroupHeaderProps, 'linkComponent'>) {
    return <SidebarGroupHeader {...props} linkComponent={NavLink} />;
}

/** One group: a header that folds, and its rows. The fold is remembered per
 *  browser under its own key, like a working folder. */
function GroupView({ group, onNavigate }: { group: ProjectsSidebarGroup; onNavigate?: () => void }) {
    const { t } = useTranslation('projects');
    const key = `nav.group.${group.foldKey ?? group.key}`;
    const [folded, setFolded] = useState(() => {
        const saved = readLocal(key);
        if (saved) return saved === 'folded';
        return !!group.startFolded && !group.selected;
    });
    useEffect(() => {
        if (group.selected && readLocal(key) == null) setFolded(false);
    }, [group.selected, key]);
    const toggle = () => {
        writeLocal(key, folded ? 'open' : 'folded');
        setFolded(!folded);
    };
    return (
        <Box>
            <GroupHeader
                title={group.title}
                hint={group.hint}
                to={group.to}
                selected={group.selected}
                start={group.start}
                end={group.end}
                action={group.action}
                fold={{ atEnd: group.foldAtEnd, folded, toggle, label: t(folded ? 'sidebar.unfold' : 'sidebar.fold', { name: group.title }) }}
                onNavigate={onNavigate}
            />
            {!folded && (
                <List disablePadding>
                    {group.live && group.live.chosen.length > 0
                        ? <LiveRows live={group.live} onNavigate={onNavigate} />
                        : group.rows.map((row) => <SidebarRow key={row.key} row={row} onNavigate={onNavigate} />)}
                    {group.rows.length === 0 && group.emptyAction && (
                        <ButtonBase
                            onClick={group.emptyAction.onClick}
                            sx={{
                                ...NAV_ROW_COMPACT_SX,
                                mx: 1,
                                width: 'calc(100% - 16px)',
                                pl: 2,
                                gap: 1,
                                justifyContent: 'flex-start',
                                color: 'text.secondary',
                                '&:hover': { backgroundColor: 'action.hover', color: 'text.primary' },
                                '& svg': { fontSize: iconSize.sm },
                            }}
                        >
                            {group.emptyAction.icon ?? <Add />}
                            <Typography variant="body2" noWrap sx={{ fontSize: fontSizes.sm }}>{group.emptyAction.label}</Typography>
                        </ButtonBase>
                    )}
                    {group.rows.length === 0 && !group.emptyAction && group.empty && (
                        <Typography variant="body2" color="text.secondary" sx={{ px: 3, py: 1 }}>{group.empty}</Typography>
                    )}
                </List>
            )}
        </Box>
    );
}

/**
 * A live group's rows: the chosen places in their order, from the scope's
 * project list (its own event stream keeps the dots current). A project is a
 * project row; a folder is a working-folder node that unfolds into its
 * sessions, as in Workdirs. A place the list does not have (yet, or any more)
 * is a plain row.
 */
function LiveRows({ live, onNavigate }: { live: SidebarLiveGroup; onNavigate?: () => void }) {
    const [params] = useSearchParams();
    const inSplit = splitIds(params);
    const { all } = useProjectList();
    const active = live.openFolder === undefined ? undefined : pickGroup(
        all?.filter((p) => p.type === 'folder' && live.chosen.some((c) => c.id === p.id)), live.openFolder, live.openGroup,
    );
    return (
        <>
            {live.chosen.map((c) => {
                const p = all?.find((x) => x.id === c.id);
                const folder = (p?.type ?? c.type) === 'folder';
                if (folder && p) {
                    return (
                        <NavTree key={c.id} items={[p]} activeId={active?.id}
                            openSession={live.openSession ?? null} to={(f) => live.folderTo(f.path ?? '', f.id)}
                            onNavigate={onNavigate} />
                    );
                }
                const to = folder && c.path ? live.folderTo(c.path, c.id) : live.projectTo(c.id);
                return (
                    <SidebarRow
                        key={c.id}
                        onNavigate={onNavigate}
                        row={{
                            key: c.id,
                            label: p?.name ?? c.name,
                            title: p?.name ?? c.name,
                            icon: folder ? <Folder /> : p?.paused ? <Pause /> : <Stack />,
                            to,
                            selected: !folder && (live.selectedProject === c.id || inSplit.includes(c.id)),
                            drag: !folder ? { id: c.id, name: p?.name ?? c.name } : undefined,
                            paused: p?.paused,
                            attention: !!p && p.threads.waiting + p.threads.failed > 0,
                            running: !!p && p.threads.working > 0,
                        }}
                    />
                );
            })}
        </>
    );
}

function SectionView({ section, onNavigate }: { section: ProjectsSidebarSection; onNavigate?: () => void }) {
    const groups = section.groups ?? [];
    return (
        <Box component="section" aria-label={section.title || undefined}>
            {section.title && (
                <GroupHeader title={section.title} to={section.to} end={section.end} settings={section.settings} action={section.action} onNavigate={onNavigate} />
            )}
            <List disablePadding>
                {section.content}
                {section.rows.length === 0 && groups.length === 0 && !section.content && section.empty && (
                    <Typography variant="body2" color="text.secondary" sx={{ px: 3, py: 1 }}>{section.empty}</Typography>
                )}
                {section.rows.map((row) => <SidebarRow key={row.key} row={row} onNavigate={onNavigate} />)}
            </List>
            {groups.map((group) => <GroupView key={group.key} group={group} onNavigate={onNavigate} />)}
        </Box>
    );
}

const EMPTY_SECTIONS: NonNullable<ProjectsSidebarProps['sections']> = [];

/** The IM block at the sidebar's top; the Projects home's enablement hint anchors here. */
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
    const list = useProjectList(showProjects || showWorkdirs);
    // Projects and Workdirs are this machine's; a remote host's are under its
    // own group (sections), from the same merged list.
    const projects = useMemo(() => list.projects?.filter(isLocal), [list.projects]);
    const folders = useMemo(() => list.folders?.filter(isLocal), [list.folders]);
    const notify = useNotify();
    const [params] = useSearchParams();
    const scope = !params.get('host') && location.pathname === paths.folder().split('?')[0] ? params.get('path') ?? '' : undefined;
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
        end: <BookmarksMenu onNavigate={onNavigate} />,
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
        end: <BookmarksMenu workdirs onNavigate={onNavigate} />,
        action: {
            label: t('workdir.add'),
            onClick: () => {
                navigate(`${paths.folder()}${paths.folder().includes('?') ? '&' : '?'}add=1`);
                onNavigate?.();
            },
        },
        rows: [],
        content: folders?.length ? <NavTree items={folders} activeId={scope === undefined ? undefined : pickGroup(folders, scope, params.get('group'))?.id}
            openSession={scope === undefined ? null : params.get('session')} to={(f) => groupHref(paths.folder(f.path ?? ''), f.id)}
            onNavigate={onNavigate} /> : undefined,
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
            // "IM Bots · 2": the number follows the name inline; the full "N bots" wording stays in the hover title.
            count: botCount ?? undefined,
            title: botCount == null ? undefined : t('im.bots', { count: botCount }),
            to: paths.im,
            selected: imRow?.selected ?? location.pathname === paths.im,
        }],
    } : null;

    return (
        <Box component="nav" aria-label={t('nav.projects')} sx={{ py: 1 }}>
            {imSection && (
                <Box id={IM_SIDEBAR_ANCHOR_ID}>
                    <SectionView section={imSection} onNavigate={onNavigate} />
                    <Divider sx={SIDEBAR_DIVIDER_SX} />
                </Box>
            )}
            {[...(projectSection ? [projectSection] : []), ...(workdirSection ? [workdirSection] : []), ...sections].map((s, i) => (
                <Box key={s.key}>
                    {i > 0 && <Divider sx={SIDEBAR_DIVIDER_SX} />}
                    <SectionView section={s} onNavigate={onNavigate} />
                </Box>
            ))}
        </Box>
    );
}

import { useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { alpha, Box, Button, ButtonBase, Checkbox, IconButton, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { SearchField } from '@tingly/ui/components/SearchField';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { radius } from '@tingly/ui/theme/radius';
import type { Thread } from '../../client';
import { useGroupFolds } from '../../hooks/useGroupFolds';
import { useThreadPins } from '../../hooks/useThreadPins';
import { timeAgo } from '../../utils/format';
import { Close, CollapseAll, ExpandAll, MultiSelect } from '../icons';
import { byRecentUpdate, needsUser, NumberedTitle, STATUS_ORDER, ThreadBadges } from '../project/threadStatus';
import { ThreadRequestSubtitle, ThreadRequestsStrip } from '../project/ThreadRequests';
import { ThreadLinkRows } from '../project/ThreadLinks';
import { PinStar, threadRunning } from './PinStar';
import { StatusBoard } from './StatusBoard';
import { StatusGroups, type GroupFold, type StatusGroup } from './StatusGroups';
import { applyPick } from './pickRange';
import { useMarquee } from './useMarquee';
import { useThreadsView, ViewSwitch } from './ViewSwitch';

interface Props {
    /** Keeps the pins apart: a project's id, or the folder's. */
    scope: string;
    threads: Thread[];
    selectedId?: string;
    onOpen: (id: string) => void;
    /** Opens a thread's running tasks from its card's count pill, or all of them from the toolbar's chip. */
    onTasks?: (threads: Thread[], anchor: HTMLElement) => void;
    /** The groups, in order, with the labels they read; by default a project's statuses. */
    groups?: StatusGroup[];
    /** Which group a thread stands in; by default its status. */
    groupOf?: (thread: Thread) => string;
    /** The line under a row's title; by default what its request or report says. */
    subtitle?: (thread: Thread) => ReactNode;
    /** The toolbar's count: "6 threads", "3 sessions". */
    countLabel: (count: number) => string;
    /** Given, leads the toolbar in place of the count: the Threads tab's view switch, which carries the count. */
    lead?: ReactNode;
    /** What the list says when there is nothing in it. */
    empty: string;
    /** Given, the toolbar offers a select mode over the non-archived threads and the bar resolves or archives the picked ones. */
    bulk?: {
        resolve: (ids: string[]) => void;
        archive: (ids: string[]) => void;
    };
}

/** What the toolbar says about the list: how many, and the tasks they run — or,
 * in the select mode, what is picked and what the picked ones can do. */
function Toolbar({ search, lead, threads, countLabel, onTasks, view, onView, canSelect, folding, selecting, picked, onToggleSelecting, onPick, onResolve, onArchive }: Pick<Props, 'threads' | 'countLabel' | 'onTasks' | 'lead'> & { search?: ReactNode; folding: { allFolded: boolean; toggleAll: () => void } | null; view: ReturnType<typeof useThreadsView>[0]; onView: ReturnType<typeof useThreadsView>[1]; canSelect: boolean; selecting: boolean; picked: number; onToggleSelecting: () => void; onPick: (all: boolean) => void; onResolve: () => void; onArchive: () => void }) {
    const { t } = useTranslation('projects');
    const busy = threads.filter((th) => th.running_tasks > 0);
    const running = busy.reduce((n, th) => n + th.running_tasks, 0);
    const pickable = threads.filter((th) => !th.archived_at);
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', flexShrink: 0, px: 1.5, py: 0.75, minHeight: 40, borderBottom: 1, borderColor: 'divider' }}>
            {search}
            {selecting ? (
                <>
                    <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('overview.selectedCount', { count: picked })}</Typography>
                    <Button size="small" disabled={picked === 0} onClick={() => onResolve()}>{t('overview.bulkResolve')}</Button>
                    <Button size="small" disabled={picked === 0} onClick={() => onArchive()}>{t('overview.bulkArchive')}</Button>
                    <Button size="small" disabled={!pickable.length} onClick={() => onPick(picked < pickable.length)}>{!pickable.length || picked < pickable.length ? t('overview.selectAll') : t('overview.selectNone')}</Button>
                    <ButtonBase aria-label={t('common.cancel')} title={t('common.cancel')} onClick={onToggleSelecting}
                        sx={{ width: 24, height: 24, borderRadius: radius.chip, fontSize: fontSizes.sm, color: 'text.secondary', '&:hover': { bgcolor: 'action.hover' } }}>✕</ButtonBase>
                </>
            ) : (
                <>
                    <Box sx={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center', gap: 1.5, overflow: 'hidden' }}>
                        {lead ?? <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{countLabel(threads.length)}</Typography>}
                        {running > 0 && (
                            <ButtonBase disabled={!onTasks} onClick={(e) => onTasks?.(busy, e.currentTarget)} title={t('rail.tasksInThreads', { tasks: running, count: busy.length })}
                                sx={{ minWidth: 0, px: 0.75, py: 0.25, borderRadius: radius.chip, fontSize: fontSizes.sm, color: 'text.secondary', border: 1, borderColor: 'divider', '&:hover': { bgcolor: 'action.hover' } }}>
                                <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{t('thread.tasksBadge', { count: running })}</Box>
                            </ButtonBase>
                        )}
                    </Box>
                    {folding && (
                        <ButtonBase aria-label={folding.allFolded ? t('overview.expandAll') : t('overview.collapseAll')} title={folding.allFolded ? t('overview.expandAll') : t('overview.collapseAll')} onClick={folding.toggleAll}
                            sx={{ width: 28, height: 28, borderRadius: radius.chip, color: 'text.secondary', '&:hover': { bgcolor: 'action.hover' }, '@media (pointer: coarse)': { minWidth: mobile.tapMin, minHeight: mobile.tapMin } }}>
                            {folding.allFolded ? <ExpandAll fontSize="small" /> : <CollapseAll fontSize="small" />}
                        </ButtonBase>
                    )}
                    {canSelect && pickable.length > 0 && (
                        <ButtonBase aria-label={t('overview.select')} title={t('overview.select')} onClick={onToggleSelecting}
                            sx={{ width: 28, height: 28, borderRadius: radius.chip, color: 'text.secondary', '&:hover': { bgcolor: 'action.hover' } }}><MultiSelect fontSize="small" /></ButtonBase>
                    )}
                    {(folding || (canSelect && pickable.length > 0)) && <Box aria-hidden sx={{ height: 18, borderLeft: 1, borderColor: 'divider' }} />}
                    <Box sx={{ flexShrink: 0 }}><ViewSwitch view={view} onChange={onView} /></Box>
                </>
            )}
        </Box>
    );
}

/**
 * A page's threads, one way wherever they are listed: a toolbar (how many, the
 * tasks they run, `List | Board`), then the list or the board, with pins and
 * the request each thread waits on answered on its row. A project's Overview and
 * a working directory's sessions both draw this; they differ in the groups,
 * the subtitle and the words, never in how the list behaves.
 */
export function ThreadsView({ scope, threads: source, selectedId, onOpen, onTasks, groups, groupOf = (th) => (th.archived_at ? 'archived' : th.status), subtitle, countLabel, empty: emptyLabel, bulk, lead }: Props) {
    const { t, i18n } = useTranslation('projects');
    const [view, setView] = useThreadsView();
    const [pinnedAt, togglePin] = useThreadPins(scope, source);
    const lanes: StatusGroup[] = groups ?? [...STATUS_ORDER.map((status) => ({ key: status, label: t(`overview.group.${status}`), collapsed: status === 'resolved' })), { key: 'archived', label: t('overview.group.archived'), collapsed: true }];
    const [query, setQuery] = useState('');
    const term = query.trim().toLowerCase();
    const empty = term ? t('overview.noMatches') : emptyLabel;
    const isPinned = (th: Thread) => pinnedAt(th) != null;
    const section = (th: Thread) => isPinned(th) ? 'pinned' : groupOf(th);
    // One scope for rendering, selection and actions. Pins form a separate lane.
    // Every group below filters this list, so each one reads updated last first.
    const threads = source.filter((th) => (isPinned(th) || lanes.some((g) => g.key === groupOf(th)))
        && (!term || th.title.toLowerCase().includes(term))).sort(byRecentUpdate);
    // The select mode and the picked threads. Archived ones are not pickable:
    // resolving or archiving them again says nothing.
    const [selecting, setSelecting] = useState(false);
    const [selection, setPicked] = useState<Set<string>>(new Set());
    const pickable = new Set(threads.filter((th) => !th.archived_at).map((th) => th.id));
    // Drop hidden picks permanently, even if a refresh or clearing the search brings them back.
    const picked = new Set([...selection].filter((id) => pickable.has(id)));
    if (picked.size !== selection.size) setPicked(picked);
    const groupPick = (key: string, label: string) => {
        const ids = threads.filter((th) => section(th) === key && pickable.has(th.id)).map((th) => th.id);
        if (!ids.length) return null;
        const count = ids.filter((id) => picked.has(id)).length;
        const all = count === ids.length;
        const mixed = count > 0 && !all;
        const toggle = () => {
            const next = new Set(picked);
            for (const id of ids) {
                if (all) next.delete(id);
                else next.add(id);
            }
            setPicked(next);
        };
        return <Checkbox size="small" checked={all} indeterminate={mixed} onChange={toggle} sx={{ p: 0.5 }}
            slotProps={{ input: { 'aria-label': t('overview.selectGroup', { group: label }), 'aria-checked': mixed ? 'mixed' : all } }} />;
    };
    // The last thread picked or unpicked: where a shift-click's range starts.
    const anchor = useRef<string | null>(null);
    const togglePick = (id: string, shift = false) => {
        const r = applyPick(picked, anchor.current, id, shift, visibleOrder());
        anchor.current = r.anchor;
        setPicked(r.picked);
    };
    const pick = (all: boolean) => setPicked(all ? new Set(pickable) : new Set());
    const exit = () => { setSelecting(false); setPicked(new Set()); anchor.current = null; };
    const act = (run: (ids: string[]) => void) => {
        const ids = [...picked].filter((id) => pickable.has(id));
        if (ids.length === 0) return;
        run(ids);
        exit();
    };
    // The user's fold choices; a group nobody touched follows its lane's default, so new threads never move it.
    const [folds, setFolds] = useGroupFolds(scope);
    const defaultFolded = (key: string) => lanes.find((g) => g.key === key)?.collapsed === true;
    const fold: GroupFold = {
        // A group folded by default still opens by itself while it holds the open thread, unless the user folded it.
        isOpen: (key, holdsSelected) => (key in folds ? !folds[key] : !defaultFolded(key) || holdsSelected),
        onToggle: (key, open) => setFolds([key], !open),
    };
    // Pinned threads leave their groups for one section above them all, newest pin first, in the list and on the board alike.
    // Parsed, not compared as text: server rows carry the server's UTC offset, a local toggle a Z.
    const pinnedMs = (th: Thread) => { const at = pinnedAt(th); return at ? Date.parse(at) : 0; };
    const pinnedList = threads.filter(isPinned).sort((a, b) => pinnedMs(b) - pinnedMs(a));
    const pinnedIds = pinnedList.map((th) => th.id);
    // The groups on screen: the pinned section and every group that has a thread.
    const pinnedShown = pinnedList.length > 0;
    const shownKeys = [...(pinnedShown ? ['pinned'] : []), ...new Set(threads.filter((th) => !isPinned(th)).map(groupOf))].filter((k) => k === 'pinned' || lanes.some((g) => g.key === k));
    const allFolded = shownKeys.every((k) => !fold.isOpen(k, false));
    // The pickable threads in the order they are on screen: the pinned section first,
    // then each group; a folded group's threads are not on screen and not in the range.
    const visibleOrder = (): string[] => {
        const ids: string[] = [];
        const sections = pinnedShown ? [{ key: 'pinned', list: pinnedList }] : [];
        for (const g of lanes) sections.push({ key: g.key, list: threads.filter((th) => groupOf(th) === g.key && !isPinned(th)) });
        for (const s of sections) {
            if (s.list.length === 0 || !fold.isOpen(s.key, s.list.some((th) => th.id === selectedId))) continue;
            for (const th of s.list) if (pickable.has(th.id)) ids.push(th.id);
        }
        return ids;
    };
    const marquee = useMarquee(selecting, picked, setPicked);
    const rows = [...pinnedList, ...threads.filter((th) => !isPinned(th))].map((th) => ({
        id: th.id, group: section(th), title: <NumberedTitle thread={th} />, selected: th.id === selectedId, needsYou: needsUser(th.status) && !th.archived_at,
        subtitle: subtitle ? subtitle(th) : <ThreadRequestSubtitle thread={th} />,
        // The list shows the thread's issues and PRs in full, under the row.
        footer: <ThreadRequestsStrip thread={th} onOpen={onOpen} />, trail: <ThreadLinkRows links={th.links} />, badges: <ThreadBadges thread={th} onTasks={onTasks} />, meta: timeAgo(th.updated_at, i18n.language),
        onClick: selecting && pickable.has(th.id) ? (e?: MouseEvent) => togglePick(th.id, !!e?.shiftKey) : undefined,
        // The select mode's checkbox stands where the star is, as on the board's cards.
        end: selecting
            ? (pickable.has(th.id) ? <Checkbox size="small" checked={picked.has(th.id)} onChange={(e) => togglePick(th.id, (e.nativeEvent as unknown as { shiftKey: boolean }).shiftKey)} onClick={(e) => e.stopPropagation()} sx={{ p: 0.5 }} /> : undefined)
            : <PinStar pinned={isPinned(th)} running={threadRunning(th)} onToggle={() => togglePin(th.id)} />,
    }));
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            <Toolbar search={bulk && (
                <SearchField fullWidth value={query} placeholder={t('overview.searchThreads')} onChange={(e) => setQuery(e.target.value)}
                    slotProps={{
                        htmlInput: { 'aria-label': t('overview.searchThreads') },
                        input: { endAdornment: query && (
                            <IconButton size="small" edge="end" aria-label={t('overview.clearSearch')} onClick={() => setQuery('')}><Close fontSize="small" /></IconButton>
                        ) },
                    }} />
            )} lead={lead} threads={threads} countLabel={countLabel} onTasks={onTasks} view={view} onView={setView} canSelect={!!bulk}
                folding={shownKeys.length > 0 ? { allFolded, toggleAll: () => setFolds(shownKeys, !allFolded) } : null}
                selecting={selecting} picked={picked.size} onToggleSelecting={() => (selecting ? exit() : setSelecting(true))}
                onPick={pick} onResolve={() => act(bulk!.resolve)} onArchive={() => act(bulk!.archive)} />
            <Box ref={marquee.ref} onMouseDown={marquee.onMouseDown} sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden' }}>
                {view === 'list'
                    ? <StatusGroups groups={pinnedShown ? [{ key: 'pinned', label: t('overview.pinned') }, ...lanes] : lanes} rows={rows} onOpen={onOpen} groupPick={selecting ? groupPick : undefined} fold={fold} empty={empty} />
                    // The board takes the pane's width and grows downward: the pane scrolls vertically, never sideways.
                    : threads.length === 0
                        ? <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{empty}</Typography>
                        : <StatusBoard threads={threads} selectedId={selectedId} onOpen={onOpen} onTasks={onTasks} groups={lanes} groupOf={groupOf} subtitle={subtitle}
                            groupPick={selecting ? groupPick : undefined} fold={fold} pinnedIds={pinnedIds} onTogglePin={togglePin}
                            selecting={selecting} picked={picked} onTogglePick={togglePick} />}
            </Box>
            {marquee.box && <Box aria-hidden sx={{ position: 'fixed', ...marquee.box, pointerEvents: 'none', zIndex: 'tooltip', border: 1, borderColor: 'primary.main', bgcolor: (t) => alpha(t.palette.primary.main, 0.12), borderRadius: radius.row }} />}
        </Box>
    );
}

import { useId } from 'react';
import { Box, Collapse } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../client';
import type { ReactNode } from 'react';
import { needsUser, STATUS_ORDER } from '../project/threadStatus';
import type { GroupFold, StatusGroup } from './StatusGroups';
import { GROUP_INDENT, GroupHeader, useFoldTimeout } from './StatusGroups';
import { ThreadCard } from './StatusColumns';

interface Props {
    threads: Thread[];
    selectedId?: string;
    onOpen: (id: string) => void;
    /** Opens the thread's running tasks from its card's count pill. */
    onTasks?: (threads: Thread[], anchor: HTMLElement) => void;
    /** Which lanes are open, and what a click on a lane's heading does: every lane folds. */
    fold: GroupFold;
    /** The lanes, in order, with the labels they read; by default the project's statuses. */
    groups?: StatusGroup[];
    groupPick?: (key: string, label: string) => ReactNode;
    /** Which lane a thread stands in; by default its status. */
    groupOf?: (thread: Thread) => string;
    /** The line under a card's title. */
    subtitle?: (thread: Thread) => ReactNode;
    /** The pinned thread ids, with `onTogglePin`; without both, cards cannot be pinned. They draw above every status. */
    pinnedIds?: string[];
    onTogglePin?: (id: string) => void;
}

// As many equal tracks as fit; a pane narrower than one track gets one full-width track.
const TRACKS = 'repeat(auto-fill, minmax(min(220px, 100%), 1fr))';
// Wide enough for a lane's heading to sit beside its cards instead of above them.
const RAIL_AT = 640;

/**
 * Threads as a board that only ever scrolls vertically: it takes the pane's
 * width, never more, and grows downward. Empty statuses are left out.
 *
 * Pinned threads draw as one section above every status, newest pin first.
 * Every section folds from its heading; a folded one keeps its heading, count
 * and, if something in it waits on the user, a dot.
 *
 * A lane per status, full width, its cards flowing left to right in as many
 * tracks as the width holds and wrapping onto further lines; in a wide pane the
 * heading moves to the left of its cards. A narrow pane is one track, a wide
 * one many, with nothing to choose.
 */
export function StatusBoard({ groupPick, threads, selectedId, onOpen, onTasks, fold, groups: lanes, groupOf = (th) => th.status, subtitle, pinnedIds, onTogglePin, selecting, picked, onTogglePick }: Props & { selecting?: boolean; picked?: Set<string>; onTogglePick?: (id: string, shift: boolean) => void }) {
    const { t } = useTranslation('projects');
    const base = useId();
    const timeout = useFoldTimeout();
    const pinned = pinnedIds != null && onTogglePin != null ? new Set(pinnedIds) : undefined;
    const toggle = onTogglePin;
    const cards = (list: Thread[]) => list.map((th) => (
        <ThreadCard key={th.id} thread={th} selectedId={selectedId} onOpen={onOpen} onTasks={onTasks} stacked subtitle={subtitle?.(th)}
            pinned={pinned?.has(th.id)} onTogglePin={pinned != null && toggle != null ? () => toggle(th.id) : undefined}
            selecting={selecting} picked={picked?.has(th.id)} onTogglePick={onTogglePick && ((shift) => onTogglePick(th.id, shift))} />
    ));
    // Pinned threads leave their statuses for one section above them all, in the stored order (newest pin first).
    const pinnedList = pinnedIds != null ? pinnedIds.map((id) => threads.find((th) => th.id === id)).filter((th): th is Thread => th != null) : [];
    const defs = lanes ?? STATUS_ORDER.map((s) => ({ key: s, label: t(`overview.group.${s}`) }));
    const groups = defs.map((g) => ({
        key: g.key,
        status: g.key,
        label: g.label,
        list: threads
            .filter((th) => groupOf(th) === g.key && !pinned?.has(th.id))
            .sort((a, b) => b.updated_at.localeCompare(a.updated_at)),
    })).filter((g) => g.list.length > 0);
    const sections = [
        ...(pinnedList.length > 0 ? [{ key: 'pinned', status: 'pinned', label: t('overview.pinned'), list: pinnedList }] : []),
        ...groups,
    ];
    if (sections.length === 0) return null;
    return (
        <Box data-board sx={{
            containerType: 'inline-size', boxSizing: 'border-box', width: '100%', minWidth: 0, overflowX: 'hidden', p: 2,
            display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', alignItems: 'start',
        }}>
            {sections.map((s, i) => {
                const open = fold.isOpen(s.key, s.list.some((th) => th.id === selectedId));
                const bodyId = `${base}-${s.key}`;
                return (
                    <Box key={s.key} role="group" aria-label={s.label} sx={{
                        minWidth: 0, py: 1.5, pt: i === 0 ? 0 : 1.5, borderTop: i === 0 ? 0 : 1, borderColor: 'divider',
                        display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', columnGap: 2, alignItems: 'start',
                        [`@container (min-width: ${RAIL_AT}px)`]: { gridTemplateColumns: '150px minmax(0, 1fr)' },
                    }}>
                        <GroupHeader pick={groupPick?.(s.key, s.label)} variant="inline" label={s.label} status={s.status} count={s.list.length}
                            needsYou={s.list.filter((th) => needsUser(th.status) && !th.archived_at).length}
                            open={open} onToggle={() => fold.onToggle(s.key, !open)} controls={bodyId} />
                        <Collapse in={open} timeout={timeout} id={bodyId} sx={{ minWidth: 0 }}>
                            <Box sx={{ minWidth: 0, pt: 0.75, pl: GROUP_INDENT, display: 'grid', gap: 0.75, gridTemplateColumns: TRACKS, [`@container (min-width: ${RAIL_AT}px)`]: { pt: 0, pl: 0 } }}>{cards(s.list)}</Box>
                        </Collapse>
                    </Box>
                );
            })}
        </Box>
    );
}

import { useState } from 'react';
import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, unwrap, type Thread, type ThreadLink } from '../../client';
import { useNotify } from '../../hooks/useNotify';
import { CheckCircle, Spinner, Warning } from '../icons';
import { colorOf, spin, type Tone } from './linkView';

/** Where resolving a conflicting PR from the card stands. `conflict`: nobody asked yet. */
export type ConflictPhase = 'conflict' | 'resolving' | 'waiting' | 'checking' | 'needs_help';

/** A PR of the thread's own that GitHub last said conflicts: what the card shows a badge for. */
export const conflicted = (l: ThreadLink) => l.kind === 'pr' && l.role === 'opened' && l.state === 'open' && l.merge_state === 'conflicts';

/**
 * How a conflicting PR's Resolve stands, from its link and the thread: a
 * Resolve whose turn is no longer running and that is not waiting on the user
 * was stopped, and needs the user like a failed one.
 */
export function conflictPhase(link: ThreadLink, thread: Pick<Thread, 'status'>): ConflictPhase {
    switch (link.resolve?.state) {
        case 'resolving':
            if (thread.status === 'working') return 'resolving';
            if (thread.status === 'waiting') return 'waiting';
            return 'needs_help';
        case 'checking':
            return 'checking';
        case 'needs_help':
            return 'needs_help';
    }
    return 'conflict';
}

const toneOf: Record<ConflictPhase, Tone> = { conflict: 'error', resolving: 'info', waiting: 'warning', checking: 'success', needs_help: 'error' };

const pill = {
    display: 'inline-flex', alignItems: 'center', gap: 0.5, height: 22, pl: 0.75, borderRadius: radius.chip, flexShrink: 0,
    fontSize: fontSizes.sm, fontWeight: 500, whiteSpace: 'nowrap', border: 1, overflow: 'hidden',
    '& svg': { fontSize: 13 },
} as const;

const action = {
    font: 'inherit', fontWeight: 600, height: '100%', px: 0.75, ml: 0.25, border: 0, borderLeft: 1, borderColor: 'inherit',
    bgcolor: 'transparent', color: 'inherit', cursor: 'pointer',
    '&:hover': { bgcolor: 'action.hover' },
    '&:disabled': { cursor: 'default', opacity: 0.6 },
    '&:focus-visible': { outline: 'none', boxShadow: (th: { palette: { primary: { main: string } } }) => `inset 0 0 0 2px ${th.palette.primary.main}` },
} as const;

// The card a badge sits on opens the thread: a click on the badge stays on it.
const stop = (e: { stopPropagation(): void }) => e.stopPropagation();

/** One conflicting PR: what stands, and Resolve (or Retry) while the user can act. */
export function ConflictBadge({ thread, link }: { thread: Thread; link: ThreadLink }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [sending, setSending] = useState(false);
    const phase = sending ? 'resolving' : conflictPhase(link, thread);
    const number = link.number;
    const stopped = phase === 'needs_help' && link.resolve?.state === 'resolving';
    const words: Record<ConflictPhase, string> = {
        conflict: t('links.conflict.badge', { number }),
        resolving: t('links.conflict.resolving', { number }),
        waiting: t('links.conflict.waiting', { number }),
        checking: t('links.conflict.checking', { number }),
        needs_help: t('links.conflict.needsHelp', { number }),
    };
    const why: Record<ConflictPhase, string> = {
        conflict: t('links.conflict.conflictTitle', { number, base: link.base || 'base' }),
        resolving: t('links.conflict.resolvingTitle'),
        waiting: t('links.conflict.waitingTitle'),
        checking: t('links.conflict.checkingTitle'),
        needs_help: stopped ? t('links.conflict.stoppedTitle') : (link.resolve?.note || t('links.conflict.needsHelpTitle')),
    };
    const canAct = phase === 'conflict' || phase === 'needs_help';
    const resolve = async (e: { stopPropagation(): void }) => {
        stop(e);
        setSending(true);
        try {
            await unwrap(api.POST('/api/v1/threads/{id}/prs/{number}/resolve-conflicts', { params: { path: { id: thread.id, number } }, body: { repo: link.repo } }));
        } catch (err) {
            notify(t('links.conflict.failed', { error: (err as Error).message }), 'error');
        } finally {
            setSending(false);
        }
    };
    const tone = toneOf[phase];
    let icon = <Warning />;
    if (phase === 'resolving') icon = <Spinner sx={{ animation: `${spin} 1s linear infinite` }} />;
    else if (phase === 'checking') icon = <CheckCircle />;
    return (
        <Box component="span" data-conflict={`${number}`} data-phase={phase} title={why[phase]} onClick={stop} onKeyDown={stop}
            sx={{ ...pill, pr: canAct ? 0 : 0.75, color: (th) => colorOf(th, tone), borderColor: (th) => colorOf(th, tone) }}>
            {icon}{words[phase]}
            {canAct && (
                <Box component="button" type="button" disabled={sending} onClick={resolve} title={t('links.conflict.resolveTitle', { base: link.base || 'base' })}
                    aria-label={t('links.conflict.resolveLabel', { number })} sx={action}>
                    {phase === 'needs_help' ? t('links.conflict.retry') : t('links.conflict.resolve')}
                </Box>
            )}
        </Box>
    );
}

/** Every conflicting PR of a thread as a badge; nothing when there is none. */
export function ConflictBadges({ thread }: { thread: Thread }) {
    const list = (thread.links ?? []).filter(conflicted);
    if (list.length === 0) return null;
    return <>{list.map((l) => <ConflictBadge key={`${l.repo}#${l.number}`} thread={thread} link={l} />)}</>;
}

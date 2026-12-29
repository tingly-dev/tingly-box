import { useState, type ReactNode } from 'react';
import { Box, Button, Link, Popover } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, unwrap, type Thread, type ThreadLink } from '../../../client';
import { useNotify } from '../../../hooks/useNotify';
import { PullRequest, Warning } from '../../icons';
import { colorOf, useLinkRef } from './linkView';
import { iconSize } from '@tingly/ui/theme/iconSize';

/** A PR of the thread's own that GitHub last said conflicts: what the card shows a mark for, for as long as GitHub says it. */
export const conflicted = (l: ThreadLink) => l.kind === 'pr' && l.role === 'opened' && l.state === 'open' && l.merge_state === 'conflicts';

// The same pill as the PR, `+N` and task pills beside it: only the icon is coloured.
const pill = {
    display: 'inline-flex', alignItems: 'center', gap: 0.5, height: 22, px: 0.75, borderRadius: radius.chip, flexShrink: 0,
    font: 'inherit', fontSize: fontSizes.sm, fontWeight: 500, whiteSpace: 'nowrap', border: 1, borderColor: 'divider', bgcolor: 'transparent',
    color: 'text.secondary', cursor: 'pointer',
    '&:hover': { borderColor: 'text.disabled', color: 'text.primary' },
    '&:focus-visible': { outline: 'none', boxShadow: (th: { palette: { primary: { main: string } } }) => `0 0 0 2px ${th.palette.primary.main}` },
    '& svg': { fontSize: iconSize.xs, color: (th: Parameters<typeof colorOf>[0]) => colorOf(th, 'error') },
} as const;

// The card a mark sits on opens the thread: a click on the mark stays on it.
const stop = (e: { stopPropagation(): void }) => e.stopPropagation();

/** Whether the details card can offer Resolve for an item: the same PRs the thread card marks, of a thread that is still open. */
export const canResolveConflicts = (thread: Thread | undefined, link: ThreadLink): thread is Thread => !!thread && thread.status !== 'resolved' && conflicted(link);

/**
 * Resolving a conflicting PR, from wherever it is offered (the card's
 * Conflicts mark, an item's details card): `start(anchor)` reads the PR from
 * GitHub again and opens the confirmation (the PR, what is wrong, what the
 * thread will be asked to do, Resolve); Resolve asks the thread. Nothing is
 * merged or pushed from here.
 */
export function useResolveConflicts(thread: Thread | undefined, link: ThreadLink): { start: (anchor: HTMLElement) => void; open: boolean; confirm: ReactNode } {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [sending, setSending] = useState(false);
    const ref = useLinkRef(thread?.links)(link);
    const base = link.base || 'base';
    const title = t('links.conflict.title', { number: link.number, base });
    const start = (el: HTMLElement) => {
        if (!thread) return;
        setAnchor(el);
        // Fresh, not polled: the server skips an item read under 30 s ago.
        void api.POST('/api/v1/projects/threads/{id}/links/refresh', { params: { path: { id: thread.id } }, body: { repo: link.repo, kind: 'pr', number: link.number } }).catch(() => undefined);
    };
    const resolve = async (e: { stopPropagation(): void }) => {
        stop(e);
        if (!thread) return;
        setSending(true);
        try {
            await unwrap(api.POST('/api/v1/projects/threads/{id}/prs/{number}/resolve-conflicts', { params: { path: { id: thread.id, number: link.number } }, body: { repo: link.repo } }));
            notify(t('links.conflict.sent', { number: link.number }), 'success');
            setAnchor(null);
        } catch (err) {
            notify(t('links.conflict.failed', { error: (err as Error).message }), 'error');
        } finally {
            setSending(false);
        }
    };
    const confirm = (
        <Popover open={!!anchor} anchorEl={anchor} onClose={() => setAnchor(null)} onClick={stop} onKeyDown={stop}
            anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}
            slotProps={{ paper: { role: 'dialog', 'aria-label': title, sx: { p: 1.5, width: 300, maxWidth: '92vw', mt: 0.5 } } }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0, fontSize: fontSizes.sm }}>
                <PullRequest sx={{ fontSize: iconSize.sm, flexShrink: 0, color: (th) => colorOf(th, 'success') }} />
                <Link href={link.url} target="_blank" rel="noopener noreferrer" underline="hover" color="text.primary" noWrap title={`${link.repo}#${link.number} ${link.title}`} sx={{ fontWeight: 600 }}>
                    {ref} {link.title}
                </Link>
            </Box>
            <Box sx={{ mt: 0.75, display: 'flex', alignItems: 'center', gap: 0.5, fontSize: fontSizes.sm, color: 'text.primary', '& svg': { fontSize: iconSize.xs, color: (th) => colorOf(th, 'error') } }}>
                <Warning />{t('links.conflict.with', { base })}
            </Box>
            <Box sx={{ mt: 0.5, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('links.conflict.explain', { base })}</Box>
            <Box sx={{ mt: 1.25, display: 'flex', justifyContent: 'flex-end' }}>
                <Button size="small" variant="contained" disableElevation disabled={sending} onClick={resolve}
                    aria-label={t('links.conflict.resolveLabel', { number: link.number })}>
                    {t('links.conflict.resolve')}
                </Button>
            </Box>
        </Popover>
    );
    return { start, open: !!anchor, confirm };
}

/**
 * One conflicting PR: a quiet "Conflicts" pill (the PR's own pill beside it
 * already says which, so the number only shows when there are several), and
 * on a tap the confirmation (`useResolveConflicts`). Opening it reads the PR
 * from GitHub again, so a conflict that is gone takes the pill with it.
 */
export function ConflictBadge({ thread, link, numbered = false }: { thread: Thread; link: ThreadLink; numbered?: boolean }) {
    const { t } = useTranslation('projects');
    const resolve = useResolveConflicts(thread, link);
    const title = t('links.conflict.title', { number: link.number, base: link.base || 'base' });
    return (
        <>
            <Box component="button" type="button" data-conflict={`${link.number}`} aria-haspopup="dialog" aria-expanded={resolve.open} aria-label={title} title={title}
                onClick={(e: React.MouseEvent<HTMLElement>) => { stop(e); resolve.start(e.currentTarget); }} onKeyDown={stop} sx={pill}>
                <Warning />{numbered ? t('links.conflict.labelNumbered', { number: link.number }) : t('links.conflict.label')}
            </Box>
            {resolve.confirm}
        </>
    );
}

/** Every conflicting PR of a thread as a mark; nothing when there is none. */
export function ConflictBadges({ thread }: { thread: Thread }) {
    const list = (thread.links ?? []).filter(conflicted);
    if (list.length === 0) return null;
    return <>{list.map((l) => <ConflictBadge key={`${l.repo}#${l.number}`} thread={thread} link={l} numbered={list.length > 1} />)}</>;
}

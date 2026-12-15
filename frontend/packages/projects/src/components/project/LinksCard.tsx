import { useState } from 'react';
import { Box, IconButton, Link, Stack, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { Thread, ThreadLink } from '../../client';
import { timeAgo } from '../../utils/format';
import { DiffIcon } from '../icons';
import { RailCard, RailShowAll, useRailList } from './infoRail';
import { canShowFiles, PrDiffDialog } from './PrDiffDialog';
import { colorOf, linkParts, LinkIcon } from './linkView';
import { peekRowSx, useLinkPeek } from './useLinkPeek';
import type { StackPlace } from './stacks';

/** The button that opens a PR's changes, beside its refresh and details buttons. */
export function FilesButton({ link, onClick }: { link: ThreadLink; onClick: () => void }) {
    const { t } = useTranslation('projects');
    return (
        <Tooltip title={t('links.files')}>
            <IconButton size="small" aria-label={t('links.filesOf', { ref: `${link.repo}#${link.number}` })} onClick={onClick}
                sx={{ p: 0.25, color: 'text.secondary', '@media (pointer: coarse)': { minWidth: 36, minHeight: 36 } }}>
                <DiffIcon sx={{ fontSize: 16 }} />
            </IconButton>
        </Tooltip>
    );
}

/** One issue or PR: its number and title as a link to GitHub, and under it
 * where it stands and how old that reading is. At the row's end, a refresh and
 * a details button (`useLinkPeek`), and, for a PR whose changes can be read,
 * the button that opens them (`onFiles`). */
export function LinkRow({ link, threadId, owner, onOpenOwner, onFiles, place }: { link: ThreadLink; threadId?: string; owner?: string; onOpenOwner?: () => void; onFiles?: () => void; /** Its place in a stack, when it is in one. */ place?: StackPlace }) {
    const { t, i18n } = useTranslation('projects');
    const parts = linkParts(link, t, place);
    const age = timeAgo(link.refreshed_at, i18n.language);
    const peek = useLinkPeek(link, threadId, false, place);
    return (
        <Stack {...peek.row} direction="row" spacing={0.75} sx={{ alignItems: 'flex-start', minWidth: 0, py: 0.625, borderTop: 1, borderColor: 'divider', ...peekRowSx }}>
            <LinkIcon link={link} />
            <Box sx={{ minWidth: 0, flex: 1 }}>
                <Link href={link.url.startsWith('https://') ? link.url : undefined} target="_blank" rel="noopener noreferrer" underline="hover" color="text.primary" title={`${link.repo}#${link.number}`}
                    sx={{ display: 'block', fontSize: fontSizes.sm, lineHeight: 1.4, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    #{link.number} {link.title}
                </Link>
                <Box sx={{ display: 'flex', flexWrap: 'wrap', columnGap: 0.75, fontSize: fontSizes.sm, color: 'text.secondary', lineHeight: 1.4 }}>
                    {owner && (onOpenOwner
                        ? <Link component="button" type="button" underline="hover" color="text.secondary" onClick={onOpenOwner} title={t('links.openThread', { title: owner })}
                            sx={{ minWidth: 0, maxWidth: '100%', fontSize: 'inherit', textAlign: 'left', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{owner}</Link>
                        : <Box component="span" sx={{ minWidth: 0, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{owner}</Box>)}
                    {parts.map((part) => (
                        <Box key={part.text} component="span" sx={{ color: (theme) => colorOf(theme, part.tone) }}>{part.text}</Box>
                    ))}
                    {link.last_error
                        ? <Box component="span" title={link.last_error} sx={{ color: (theme) => colorOf(theme, 'warning') }}>{t('links.stale', { age })}</Box>
                        : link.state === 'open' && age && <Box component="span" title={t('links.readTitle')}>{age}</Box>}
                </Box>
            </Box>
            <Box sx={{ mt: '-2px', display: 'flex', alignItems: 'center' }}>
                {onFiles && <FilesButton link={link} onClick={onFiles} />}
                {peek.actions}
            </Box>
            {peek.overlay}
        </Stack>
    );
}

/** A thread's issues, in the thread's info rail. Absent when it touched none. */
export function ThreadIssuesCard({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    const issues = (thread.links ?? []).filter((l) => l.kind === 'issue');
    const list = useRailList(issues);
    if (issues.length === 0) return null;
    return (
        <RailCard id="issues" title={t('links.issues')} aside={String(issues.length)}>
            <Box sx={{ mx: -0.25 }}>
                {list.shown.map((link) => <LinkRow key={`${link.repo}/${link.kind}/${link.number}`} link={link} threadId={thread.id} />)}
            </Box>
            <RailShowAll total={issues.length} more={list.more} onClick={list.showAll} />
        </RailCard>
    );
}

/**
 * A thread's PRs, in the thread's info rail: each with its own changes one
 * button away (where an open PR can also be merged). Before the thread has any
 * PR, a branch with commits says so and how far it is ahead, as a fact: the
 * PR is opened and merged on GitHub or by asking the thread, not from a rail
 * button. Once it has PRs nothing is said about a gap, since after a squash
 * merge the branch still counts its commits as ahead.
 */
export function ThreadPrsCard({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    const prs = (thread.links ?? []).filter((l) => l.kind === 'pr');
    const [showing, setShowing] = useState<ThreadLink | null>(null);
    const list = useRailList(prs);
    const noPrYet = prs.length === 0 && !!thread.branch && thread.commits_ahead > 0 && !thread.merged_at;
    if (prs.length === 0 && !noPrYet) return null;
    return (
        <RailCard id="prs" title={t('links.prs')} aside={prs.length > 0 ? String(prs.length) : undefined}>
            <Box sx={{ mx: -0.25 }}>
                {list.shown.map((link) => <LinkRow key={`${link.repo}/${link.kind}/${link.number}`} link={link} threadId={thread.id} onFiles={canShowFiles(link) ? () => setShowing(link) : undefined} />)}
            </Box>
            <RailShowAll total={prs.length} more={list.more} onClick={list.showAll} />
            {noPrYet && (
                <Box>
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.primary' }}>
                        {t('links.noPr', { base: thread.base_branch })} · {t('thread.commits', { count: thread.commits_ahead })} · {t('thread.files', { count: thread.files_changed })}
                    </Typography>
                    {thread.uncommitted && <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('thread.uncommitted')}</Typography>}
                </Box>
            )}
            {showing && <PrDiffDialog thread={thread} link={showing} open onClose={() => setShowing(null)} />}
        </RailCard>
    );
}

export interface ProjectLink {
    link: ThreadLink;
    threadId: string;
    /** The title of the thread that opened or touched it. */
    owner: string;
    /** That thread's number in the project; 0 for the coordinator's own. */
    seq: number;
    /** That thread's status, for the line that names it under the item. */
    status?: string;
}

/** Every issue and PR the project's threads touched, newest first, each with its thread. */
export function collectLinks(threads: Thread[]): ProjectLink[] {
    return threads
        .flatMap((th) => (th.links ?? []).map((link) => ({ link, threadId: th.id, owner: th.title, seq: th.seq ?? 0, status: th.status })))
        .sort((a, b) => Date.parse(b.link.created_at) - Date.parse(a.link.created_at));
}

import { Box, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { Thread, ThreadLink } from '../../../client';
import { RailCard, RailShowAll, useRailList } from '../threads/infoRail';
import { linkKey } from './linkView';
import { LinkItem } from './LinkItem';

/** A thread's issues, in the thread's info rail. Absent when it touched none. */
export function ThreadIssuesCard({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    const issues = (thread.links ?? []).filter((l) => l.kind === 'issue');
    const list = useRailList(issues);
    if (issues.length === 0) return null;
    return (
        <RailCard id="issues" title={t('links.issues')} aside={String(issues.length)}>
            <Box sx={{ mx: -0.25 }}>
                {list.shown.map((link) => <LinkItem key={linkKey(link)} link={link} thread={thread} surface="rail" />)}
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
    const list = useRailList(prs);
    const noPrYet = prs.length === 0 && !!thread.branch && thread.commits_ahead > 0 && !thread.merged_at;
    if (prs.length === 0 && !noPrYet) return null;
    return (
        <RailCard id="prs" title={t('links.prs')} aside={prs.length > 0 ? String(prs.length) : undefined}>
            <Box sx={{ mx: -0.25 }}>
                {list.shown.map((link) => <LinkItem key={linkKey(link)} link={link} thread={thread} surface="rail" />)}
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

import { useCallback, useId, useMemo, type ReactNode } from 'react';
import { Box, Collapse, IconButton, Link, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type Thread } from '../../../client';
import { describeOutcome, useLinkRefresh } from '../../../hooks/useLinkRefresh';
import { useGroupFolds } from '../../../hooks/useGroupFolds';
import { Refresh, Spinner } from '../../icons';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { DisclosureRow } from '@tingly/ui/components/Disclosure';
import { useFoldTimeout } from '../threads/StatusGroups';
import { collectLinks, type ProjectLink } from './LinksCard';
import { spin, stop, subRowSx, subRowsSx } from './linkView';
import { LinkItem } from './LinkItem';
export { rowParts } from './linkView';
import { NumberedTitle, threadRef, ThreadStateMark } from '../threads/threadStatus';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { fontWeights } from '@tingly/ui/theme/text';

/** Whether an item matches a search term (trimmed, lower case): its title, `#N`, `repo#N`, or a thread it belongs to. */
export function linkMatches({ link, owner }: ProjectLink, term: string): boolean {
    if (!term) return true;
    const num = `#${link.number}`;
    return link.title.toLowerCase().includes(term) || owner.toLowerCase().includes(term) || term === num || term === String(link.number) || `${link.repo}${num}`.toLowerCase().includes(term);
}

/** Whether an item is still open; merged and closed ones are finished. */
export const isOpenLink = ({ link }: ProjectLink) => link.state === 'open';

/** One issue or PR with every thread that recorded it: the item the row
 * shows (the freshest reading) and its threads, the one that opened it first. */
interface Item {
    key: string;
    link: ProjectLink['link'];
    owners: ProjectLink[];
}

/** The rows of the page: one per issue or PR, however many threads recorded it, newest first. */
export function itemsOf(rows: ProjectLink[]): Item[] {
    const byKey = new Map<string, Item>();
    for (const r of rows) {
        const key = `${r.link.repo}/${r.link.kind}/${r.link.number}`;
        const item = byKey.get(key);
        if (!item) byKey.set(key, { key, link: r.link, owners: [r] });
        else {
            item.owners.push(r);
            if (Date.parse(r.link.refreshed_at ?? '') > Date.parse(item.link.refreshed_at ?? '')) item.link = r.link;
        }
    }
    const opened = (r: ProjectLink) => (r.link.role === 'opened' ? 0 : 1);
    for (const item of byKey.values()) item.owners.sort((a, b) => opened(a) - opened(b));
    return [...byKey.values()];
}

/** An item's threads under its row, one line each, the way a thread's row
 * lists its issues and PRs: the thread's state mark, `#3 title` that opens
 * it, and its state. The coordinator's own item says so, with nothing to open. */
function OwnerRows({ owners, coordinatorId, onOpen }: { owners: ProjectLink[]; coordinatorId?: string; onOpen: (threadId: string) => void }) {
    const { t } = useTranslation('projects');
    return (
        <Box data-owner-rows onClick={stop} onKeyDown={stop} sx={subRowsSx}>
            {owners.map((o) => (
                <Box key={o.threadId} data-owner-row={o.threadId} sx={subRowSx}>
                    {o.threadId === coordinatorId
                        ? <Box component="span" sx={{ flex: '1 1 7rem', minWidth: 0, color: 'text.secondary' }}>{t('links.coordinator')}</Box>
                        : <>
                            {o.status && <ThreadStateMark status={o.status} />}
                            <Link component="button" type="button" underline="hover" color="text.primary" onClick={() => onOpen(o.threadId)} title={t('links.openThread', { title: threadRef({ seq: o.seq, title: o.owner }) })}
                                sx={{ flex: '1 1 7rem', minWidth: 0, fontSize: 'inherit', textAlign: 'left', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                <NumberedTitle thread={{ seq: o.seq, title: o.owner }} />
                            </Link>
                            {o.status && <Box component="span" sx={{ flexShrink: 0, color: 'text.secondary' }}>{t(`thread.status.${o.status}`)}</Box>}
                        </>}
                </Box>
            ))}
        </Box>
    );
}

/** One issue or PR in the list, with the threads it belongs to under it (`LinkItem`, surface `projectList`). Refresh goes through the thread that opened it; its Files changed reads that thread's diff. */
function ItemRow({ item: { link, owners }, onOpen, coordinatorId, threadOf }: { item: Item; onOpen: (threadId: string) => void; coordinatorId?: string; threadOf: (id: string) => Thread | undefined }) {
    return <LinkItem link={link} surface="projectList" thread={threadOf(owners[0].threadId)} threadId={owners[0].threadId} trail={<OwnerRows owners={owners} coordinatorId={coordinatorId} onOpen={onOpen} />} />;
}

/** The fold key of the finished group; folded until the user opens it, as the thread list's Resolved. */
const CLOSED = 'closed';

/**
 * The project's issues and PRs, the Threads tab's other view
 * (`.design/projects-threads-tab.md`), drawn the way the thread list draws its
 * threads: the same toolbar (the view switch where the count is, the refresh at
 * the end), then quiet folding groups of `ListRow`s: open PRs, open issues, and
 * the merged and closed ones folded at the bottom. Only the list scrolls; the
 * toolbar stays put. The coordinator's own items are listed with the threads'.
 */
export function ProjectLinks({ projectId, threads, coordinator, onOpen, lead, query = '' }: {
    projectId: string;
    threads: Thread[];
    /** The coordinator's thread: the PRs and issues it opened itself are listed too. */
    coordinator?: Thread;
    onOpen: (threadId: string) => void;
    /** Leads the toolbar: the view switch. */
    lead?: ReactNode;
    /** Given, only the items it matches (`linkMatches`) are listed: the Threads tab's one search, shared with the thread view. */
    query?: string;
}) {
    const { t } = useTranslation('projects');
    const call = useCallback(() => unwrap(api.POST('/api/v1/projects/{id}/links/refresh', { params: { path: { id: projectId } } })), [projectId]);
    const { busy, outcome, run } = useLinkRefresh(call);
    const said = describeOutcome(outcome, t);
    const [folds, setFolds] = useGroupFolds(`${projectId}.links`);
    const timeout = useFoldTimeout();
    const base = useId();
    // Every thread event re-renders the list; the sort only moves when a thread's links do.
    const all = useMemo(() => projectLinks(threads, coordinator), [threads, coordinator]);
    const term = query.trim().toLowerCase();
    const rows = useMemo(() => (term ? all.filter((r) => linkMatches(r, term)) : all), [all, term]);
    const byId = useMemo(() => new Map([...threads, ...(coordinator ? [coordinator] : [])].map((th) => [th.id, th])), [threads, coordinator]);
    // Refresh all refreshes the project's open items, whatever the search shows.
    const open = rows.filter(isOpenLink);
    const anyOpen = term ? all.some(isOpenLink) : open.length > 0;
    const closed = rows.filter((r) => !isOpenLink(r));
    const group = (key: string, label: string, rowsIn: ProjectLink[]) => {
        const list = itemsOf(rowsIn);
        if (list.length === 0) return null;
        const unfolded = key in folds ? !folds[key] : key !== CLOSED;
        const bodyId = `${base}-${key}`;
        return (
            <Box component="section" aria-label={label} sx={{ mb: 1.5 }}>
                <DisclosureRow open={unfolded} onToggle={() => setFolds([key], unfolded)} aria-controls={bodyId} aria-label={`${label} ${list.length}`}
                    sx={{ gap: 1, py: 0.5, '@media (pointer: coarse)': { minHeight: mobile.tapMin } }}>
                    <Box component="span" sx={{ fontSize: fontSizes.sm, fontWeight: fontWeights.semibold }}>{label}</Box>
                    <Box component="span" sx={{ fontSize: fontSizes.sm, color: 'text.disabled' }}>{list.length}</Box>
                </DisclosureRow>
                <Collapse in={unfolded} timeout={timeout} id={bodyId}>
                    {list.map((item) => <ItemRow key={item.key} item={item} onOpen={onOpen} coordinatorId={coordinator?.id} threadOf={(id) => byId.get(id)} />)}
                </Collapse>
            </Box>
        );
    };
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            <Box sx={{ flexShrink: 0, display: 'flex', alignItems: 'center', gap: 1, px: 1.5, py: 0.75, minHeight: 40, borderBottom: 1, borderColor: 'divider' }}>
                {lead && <Box sx={{ flexShrink: 0 }}>{lead}</Box>}
                <Box sx={{ flex: 1 }} />
                {said && <Typography role="status" sx={{ fontSize: fontSizes.sm, color: 'text.secondary', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{said}</Typography>}
                {anyOpen && (
                    <IconButton size="small" aria-label={busy ? t('links.refreshing') : t('links.refreshAll')} title={t('links.refreshAll')} aria-busy={busy} disabled={busy} onClick={() => void run()} sx={{ color: 'text.secondary' }}>
                        {busy ? <Spinner sx={{ fontSize: iconSize.md, animation: `${spin} 1s linear infinite` }} /> : <Refresh sx={{ fontSize: iconSize.md }} />}
                    </IconButton>
                )}
            </Box>
            {/* A plain block, not a flex column: a flex item that clips (a card, a Collapse) shrinks to the pane and cuts its own rows instead of letting the pane scroll. */}
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden' }}>
                {rows.length === 0
                    ? <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{term ? t('links.noMatches') : t('links.empty')}</Typography>
                    : <Box sx={{ py: 1 }}>
                        {group('pr', t('links.prs'), open.filter((r) => r.link.kind === 'pr'))}
                        {group('issue', t('links.issues'), open.filter((r) => r.link.kind === 'issue'))}
                        {group(CLOSED, t('links.closedGroup'), closed)}
                    </Box>}
            </Box>
        </Box>
    );
}

/** The project's items: every thread's, and the coordinator's own, newest first. */
export function projectLinks(threads: Thread[], coordinator?: Thread): ProjectLink[] {
    return collectLinks(coordinator ? [coordinator, ...threads.filter((th) => th.id !== coordinator.id)] : threads);
}

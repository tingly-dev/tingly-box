import { useCallback, useId, useMemo, type ReactNode } from 'react';
import { Box, Collapse, IconButton, Link, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type Thread } from '../../client';
import { describeOutcome, useLinkRefresh } from '../../hooks/useLinkRefresh';
import { useGroupFolds } from '../../hooks/useGroupFolds';
import { timeAgo } from '../../utils/format';
import { Refresh, Spinner } from '../icons';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { DisclosureRow } from '../common/Disclosure';
import { ListRow } from '../ListRow';
import { useFoldTimeout } from '../workspace/StatusGroups';
import { collectLinks, type ProjectLink } from './LinksCard';
import { colorOf, linkParts, LinkIcon, spin } from './linkView';
import { stop, subRowSx, subRowsSx } from './ThreadLinks';
import { pill } from './ThreadLinkPills';
import { threadRef, ThreadStateMark } from './threadStatus';
import { peekRowSx, useLinkPeek } from './useLinkPeek';
import { groupStacks, placeOf, stackPlaces, type StackPlace } from './stacks';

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
                            {/* The thread's number as a chip (the outlined pill of a card's PR), then its title: both open it. */}
                            {o.seq > 0 && (
                                <Box component="button" type="button" data-thread-chip onClick={() => onOpen(o.threadId)} aria-label={t('links.openThread', { title: threadRef({ seq: o.seq, title: o.owner }) })}
                                    title={t('links.openThread', { title: threadRef({ seq: o.seq, title: o.owner }) })} sx={{ font: 'inherit', bgcolor: 'transparent', ...pill, height: 20, fontVariantNumeric: 'tabular-nums' }}>#{o.seq}</Box>
                            )}
                            <Link component="button" type="button" underline="hover" color="text.primary" onClick={() => onOpen(o.threadId)} title={t('links.openThread', { title: threadRef({ seq: o.seq, title: o.owner }) })}
                                sx={{ flex: '1 1 7rem', minWidth: 0, fontSize: 'inherit', textAlign: 'left', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                {o.owner}
                            </Link>
                            {o.status && <Box component="span" sx={{ flexShrink: 0, color: 'text.secondary' }}>{t(`thread.status.${o.status}`)}</Box>}
                        </>}
                </Box>
            ))}
        </Box>
    );
}

/** Where an item stands, as its row's second line says it: "Open" is left
 * out (the mark already says so), and what is wrong (failing checks,
 * conflicts, blocked, behind) comes last. */
export function rowParts(link: ProjectLink['link'], t: Parameters<typeof linkParts>[1], place?: StackPlace) {
    const parts = linkParts(link, t, place).filter((p) => !(link.state === 'open' && !link.draft && p.text === t('links.open')));
    const problems = new Set(['links.checksFailing', 'links.conflicts', 'links.blocked', 'links.behind'].map((k) => t(k)));
    const wrong = (p: { text: string }) => problems.has(p.text);
    return [...parts.filter((p) => !wrong(p)), ...parts.filter(wrong)];
}

/** One issue or PR, drawn as a thread is in the thread list (`ListRow`): its
 * kind and state in the mark, `#12 title` as a link to GitHub, under it where
 * it stands, at the right how old the reading is and the row's refresh and
 * details, and below the row the threads it belongs to, as a thread's row
 * lists its PRs. */
function ItemRow({ item: { link, owners }, onOpen, coordinatorId, place }: { item: Item; onOpen: (threadId: string) => void; coordinatorId?: string; /** Its place in a stack, when it is in one. */ place?: StackPlace }) {
    const { t, i18n } = useTranslation('projects');
    // A row's refresh (and a stack merge) goes through a thread that records the item: the one that opened it.
    const peek = useLinkPeek(link, owners[0].threadId, false, place);
    const read = timeAgo(link.refreshed_at, i18n.language);
    return (
        <Box {...peek.row} sx={peekRowSx}>
            <ListRow
                mark={<LinkIcon link={link} />}
                markAtTitle
                title={<Link href={link.url.startsWith('https://') ? link.url : undefined} target="_blank" rel="noopener noreferrer" underline="hover" color="inherit" title={`${link.repo}#${link.number}`}>#{link.number} {link.title}</Link>}
                subtitle={<Box component="span" sx={{ display: 'flex', alignItems: 'center', columnGap: 0.75, minWidth: 0 }}>
                    {rowParts(link, t, place).map((part) => <Box key={part.text} component="span" sx={{ flexShrink: 0, color: (theme) => colorOf(theme, part.tone) }}>{part.text}</Box>)}
                    {link.last_error && <Box component="span" title={link.last_error} sx={{ flexShrink: 0, color: (theme) => colorOf(theme, 'warning') }}>{t('links.stale', { age: read })}</Box>}
                </Box>}
                // Short, as the Library's: the pane is narrow and the title needs the room.
                meta={link.state === 'open' && !link.last_error && read ? <span title={`${t('links.readTitle')} · ${read}`}>{timeAgo(link.refreshed_at, i18n.language, true)}</span> : undefined}
                end={peek.actions}
                trail={<OwnerRows owners={owners} coordinatorId={coordinatorId} onOpen={onOpen} />}
                sx={{ py: 0.75 }}
            />
            {peek.overlay}
        </Box>
    );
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
export function ProjectLinks({ projectId, threads, coordinator, onOpen, lead }: {
    projectId: string;
    threads: Thread[];
    /** The coordinator's thread: the PRs and issues it opened itself are listed too. */
    coordinator?: Thread;
    onOpen: (threadId: string) => void;
    /** Leads the toolbar: the view switch. */
    lead?: ReactNode;
}) {
    const { t } = useTranslation('projects');
    const call = useCallback(() => unwrap(api.POST('/api/v1/projects/{id}/links/refresh', { params: { path: { id: projectId } } })), [projectId]);
    const { busy, outcome, run } = useLinkRefresh(call);
    const said = describeOutcome(outcome, t);
    const [folds, setFolds] = useGroupFolds(`${projectId}.links`);
    const timeout = useFoldTimeout();
    const base = useId();
    // Every thread event re-renders the list; the sort only moves when a thread's links do.
    const rows = useMemo(() => projectLinks(threads, coordinator), [threads, coordinator]);
    const open = rows.filter(isOpenLink);
    const closed = rows.filter((r) => !isOpenLink(r));
    // Stacks across the project's threads: a stack's PRs may come from more than one.
    const places = useMemo(() => stackPlaces(rows.map((r) => r.link)), [rows]);
    const group = (key: string, label: string, rowsIn: ProjectLink[]) => {
        const list = itemsOf(rowsIn);
        if (list.length === 0) return null;
        const unfolded = key in folds ? !folds[key] : key !== CLOSED;
        const bodyId = `${base}-${key}`;
        return (
            <Box component="section" aria-label={label} sx={{ mb: 1.5 }}>
                <DisclosureRow open={unfolded} onToggle={() => setFolds([key], unfolded)} aria-controls={bodyId} aria-label={`${label} ${list.length}`}
                    sx={{ gap: 1, py: 0.5, '@media (pointer: coarse)': { minHeight: mobile.tapMin } }}>
                    <Box component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600 }}>{label}</Box>
                    <Box component="span" sx={{ fontSize: fontSizes.sm, color: 'text.disabled' }}>{list.length}</Box>
                </DisclosureRow>
                <Collapse in={unfolded} timeout={timeout} id={bodyId}>
                    {groupStacks(list, (i) => i.link, places).map((item, i, all) => {
                        const place = item.link.state === 'open' ? placeOf(places, item.link) : undefined;
                        // An open stack's rows sit together, top first, under one line that says so.
                        const prev = i > 0 ? placeOf(places, all[i - 1].link) : undefined;
                        const first = !!place && prev?.key !== place.key;
                        return (
                            <Box key={item.key}>
                                {first && <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', px: 1.5, pt: 0.75 }}>{t('links.stack.group', { count: place.size, base: place.base })}</Typography>}
                                <ItemRow item={item} onOpen={onOpen} coordinatorId={coordinator?.id} place={place} />
                            </Box>
                        );
                    })}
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
                {open.length > 0 && (
                    <IconButton size="small" aria-label={busy ? t('links.refreshing') : t('links.refreshAll')} title={t('links.refreshAll')} aria-busy={busy} disabled={busy} onClick={() => void run()} sx={{ color: 'text.secondary' }}>
                        {busy ? <Spinner sx={{ fontSize: 18, animation: `${spin} 1s linear infinite` }} /> : <Refresh sx={{ fontSize: 18 }} />}
                    </IconButton>
                )}
            </Box>
            {/* A plain block, not a flex column: a flex item that clips (a card, a Collapse) shrinks to the pane and cuts its own rows instead of letting the pane scroll. */}
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden' }}>
                {rows.length === 0
                    ? <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{t('links.empty')}</Typography>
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

import { BookmarkList } from '../BookmarkList';
import { useEffect, useMemo, useState, type ComponentProps } from 'react';
import { Box, IconButton, Tab, Tabs, type BoxProps } from '@mui/material';
import { SearchField } from '@tingly/ui/components/SearchField';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../client';
import { ConfirmDialog } from '@tingly/ui';
import { needsUser } from './threadStatus';
import { threadOps } from './threadOps';
import { threadMatches, ThreadsView } from '../workspace/ThreadsView';
import { Close } from '../icons';
import { Library } from './Library';
import { isOpenLink, linkMatches, ProjectLinks, projectLinks } from './ProjectLinks';
import { BySwitch, useThreadsBy, type ThreadsBy } from '../workspace/ViewSwitch';
import { useNotify } from '../../hooks/useNotify';
import { readLocal, writeLocal } from '../../utils/storage';
import { NeedsYouView, needsYouCount } from './NeedsYouView';
import { useThreadRequestsContext } from '../../hooks/threadRequests';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

export type OverviewTab = 'needs' | 'threads' | 'library' | 'files' | 'bookmarks';
/** What a band window opens on: a tab, or the Threads tab's issues and PRs. */
export type OverviewOpen = OverviewTab | 'links';

/** What the Needs you tab shows and answers with, besides the threads the pane already has. */
export type NeedsYouProps = Omit<ComponentProps<typeof NeedsYouView>, 'threads' | 'onOpen'>;

const TAB_KEY = 'overview.tab';
const TABS: OverviewTab[] = ['needs', 'threads', 'library', 'files', 'bookmarks'];

/** The tab the user last picked, per browser. Issues & PRs was a tab of its
 * own: that choice reads as the Threads tab (`useThreadsBy` reads it as its
 * view), until the user picks a tab again. */
function storedTab(): OverviewTab | null {
    const v = readLocal(TAB_KEY);
    if (v === 'links') return 'threads';
    return v && (TABS as string[]).includes(v) ? (v as OverviewTab) : null;
}

export function OverviewPane({ docked, projectId, threads, coordinator, onOpen, onTasks, libraryKey, libraryFocus, selectedId, initialTab, needs, projectFiles, onBookmark }: { docked?: boolean; projectId: string; threads: Thread[]; /** The coordinator's thread: its own issues and PRs are listed with the threads'. */ coordinator?: Thread; onOpen: (id: string) => void; /** Opens a thread's running tasks from its card's count pill, or all of them from the toolbar's chip. */ onTasks?: (threads: Thread[], anchor: HTMLElement) => void; libraryKey: number; /** A path to show in the Library (Library's `focus`). */ libraryFocus?: { path: string; n: number } | null; selectedId?: string; /** Opens on this tab or view (a band window), without remembering it. */ initialTab?: OverviewOpen; /** Given, the pane leads with the Needs you tab. */ needs?: NeedsYouProps; /** The project's Project files setting: without it there is no such tab. */ projectFiles?: boolean; onBookmark?: () => void }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const requests = useThreadRequestsContext();
    const waiting = needs ? needsYouCount(needs.decisions, needs.proposals, threads, requests?.byThread) : threads.filter((th) => needsUser(th.status)).length;
    const [picked, setPicked] = useState<OverviewTab | null>(() => (initialTab === 'links' ? 'threads' : initialTab) ?? storedTab());
    const [by, setBy] = useThreadsBy(initialTab === 'links' ? 'links' : undefined, !initialTab);
    // Before the user has ever picked one: Needs you while something waits
    // (the count can arrive after the first render), else Threads. Without
    // the Needs you props there is no such tab.
    const wanted = picked ?? (waiting > 0 ? 'needs' : 'threads');
    const tab = (wanted === 'needs' && !needs) || (wanted === 'files' && !projectFiles) ? 'threads' : wanted;
    // A path to show brings the Library tab up, even if another was picked in this pane.
    useEffect(() => { if (libraryFocus) setPicked('library'); }, [libraryFocus]);
    const pick = (v: OverviewTab) => {
        setPicked(v);
        if (!initialTab) writeLocal(TAB_KEY, v);
    };
    // The bulk confirm: one dialog for the picked threads, then they are
    // resolved or archived one by one — each is re-checked server-side, and
    // one refusal does not stop the others.
    const [bulk, setBulk] = useState<{ action: 'resolve' | 'archive'; ids: string[] } | null>(null);
    const [acting, setActing] = useState(false);
    const countBadge = waiting > 0 && (
        <Box component="span" aria-hidden sx={{ px: 0.75, minWidth: 18, borderRadius: radius.pill, bgcolor: 'warning.main', color: 'warning.contrastText', fontSize: fontSizes.micro, fontWeight: 600, lineHeight: '18px', textAlign: 'center' }}>{waiting}</Box>
    );
    // One search for both views of the tab (`.design/projects-threads-tab.md`): switching keeps it, and each count says how many it matches.
    const [query, setQuery] = useState('');
    const term = query.trim().toLowerCase();
    const openLinks = useMemo(() => projectLinks(threads, coordinator).filter((r) => isOpenLink(r) && linkMatches(r, term)).length, [threads, coordinator, term]);
    const threadCount = term ? threads.filter((th) => threadMatches(th, term)).length : threads.length;
    const bySwitch = <BySwitch by={by} onChange={setBy} threads={threadCount} links={openLinks} />;
    // A view, once shown, stays mounted while the tab is open: switching back finds its scroll, folds and picks as they were.
    const [shown, setShown] = useState<Set<ThreadsBy>>(() => new Set([by]));
    if (tab === 'threads' && !shown.has(by)) setShown(new Set([...shown, by]));
    const searchLabel = by === 'links' ? t('overview.searchLinks') : t('overview.searchThreads');
    const viewBox = (v: ThreadsBy): BoxProps => (v === by
        ? { sx: { height: '100%' } }
        : { 'aria-hidden': true, sx: { position: 'absolute', inset: 0, visibility: 'hidden' } });
    const runBulk = async () => {
        if (!bulk) return;
        setActing(true);
        let ok = 0;
        let failed = 0;
        for (const id of bulk.ids) {
            try {
                await (bulk.action === 'resolve' ? threadOps(id).finish() : threadOps(id).archiveSession());
                ok += 1;
            } catch {
                failed += 1;
            }
        }
        setActing(false);
        setBulk(null);
        const key = bulk.action === 'resolve' ? 'overview.bulkResolved' : 'overview.bulkArchived';
        const failedPart = failed > 0 ? t('overview.bulkFailedSuffix', { count: failed }) : '';
        notify(t(key, { ok, failed: failedPart }), failed > 0 ? 'warning' : 'success');
    };
    // In a full-height pane the tab strip (including its divider) is the header.
    const tabHeight = docked ? 51 : 44;
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            {/* Tabs only: a control of one view does not live in this row, where a narrow pane would squeeze it or a tab out. */}
            <Box sx={{ borderBottom: docked || tab === 'library' || tab === 'files' || tab === 'bookmarks' ? 1 : 0, borderColor: 'divider' }}>
                <Tabs value={tab} onChange={(_, v) => pick(v)} variant="scrollable" scrollButtons="auto" sx={{ px: 1, minHeight: tabHeight, '& .MuiTab-root': { minHeight: tabHeight, minWidth: 0 } }}>
                    {needs && (
                        <Tab value="needs" aria-label={waiting > 0 ? t('needsYou.tabCount', { count: waiting }) : undefined}
                            label={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>{t('needsYou.title')}{countBadge}</Box>} />
                    )}
                    {/* The waiting count is on Needs you when there is one; without it, Threads carries it as before. */}
                    <Tab value="threads" aria-label={!needs && waiting > 0 ? t('overview.threadsWaiting', { count: waiting }) : undefined}
                        label={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>{t('overview.threads')}{!needs && countBadge}</Box>} />
                    <Tab value="bookmarks" label={t('bookmarks.title')} />
                    <Tab value="library" label={t('overview.library')} />
                    {projectFiles && <Tab value="files" label={t('overview.projectFiles')} />}
                </Tabs>
            </Box>
            <Box sx={{ flex: 1, minHeight: 0, ...((tab === 'library' || tab === 'files' || tab === 'bookmarks') && { overflowY: 'auto', overflowX: 'hidden' }) }}>
                {tab === 'needs' && needs ? (
                    <NeedsYouView {...needs} threads={threads} onOpen={onOpen} />
                ) : tab === 'threads' ? (
                    <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
                        <Box sx={{ flexShrink: 0, px: 1.5, pt: 0.75 }}>
                            <SearchField fullWidth value={query} placeholder={searchLabel} onChange={(e) => setQuery(e.target.value)}
                                slotProps={{
                                    htmlInput: { 'aria-label': searchLabel },
                                    input: { endAdornment: query && (
                                        <IconButton size="small" edge="end" aria-label={t('overview.clearSearch')} onClick={() => setQuery('')}><Close fontSize="small" /></IconButton>
                                    ) },
                                }} />
                        </Box>
                        <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
                            {shown.has('threads') && (
                                <Box {...viewBox('threads')}>
                                    <ThreadsView lead={bySwitch} scope={projectId} threads={threads} selectedId={selectedId} onOpen={onOpen} onTasks={onTasks} query={query}
                                        countLabel={(count) => t('overview.threadCount', { count })} empty={t('overview.noThreads')}
                                        bulk={{
                                            resolve: (ids) => setBulk({ action: 'resolve', ids }),
                                            archive: (ids) => setBulk({ action: 'archive', ids }),
                                        }} />
                                </Box>
                            )}
                            {shown.has('links') && (
                                <Box {...viewBox('links')}>
                                    <ProjectLinks projectId={projectId} threads={threads} coordinator={coordinator} onOpen={onOpen} lead={bySwitch} query={query} />
                                </Box>
                            )}
                        </Box>
                    </Box>
                ) : tab === 'bookmarks' ? (
                    <BookmarkList project={projectId} onNavigate={onBookmark} />
                ) : tab === 'files' ? (
                    // The directories the project covers, read-only, in the Library's own tree and preview.
                    <Library key={`${projectId}:dirs`} projectId={projectId} source="dirs" refreshKey={libraryKey} />
                ) : <Library key={projectId} projectId={projectId} refreshKey={libraryKey} focus={libraryFocus} />}
            </Box>
            <ConfirmDialog
                open={bulk !== null}
                title={bulk?.action === 'resolve' ? t('overview.bulkResolveConfirm', { count: bulk.ids.length }) : t('overview.bulkArchiveConfirm', { count: bulk?.ids.length ?? 0 })}
                description={bulk?.action === 'archive' ? t('overview.bulkArchiveBody') : undefined}
                loading={acting}
                confirmLabel={bulk?.action === 'resolve' ? t('overview.bulkResolve') : t('overview.bulkArchive')}
                confirmColor={bulk?.action === 'archive' ? 'warning' : 'primary'}
                onClose={() => setBulk(null)}
                onConfirm={() => void runBulk()}
            />
        </Box>
    );
}

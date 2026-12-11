import { useMemo, useState, type ComponentProps } from 'react';
import { Box, Tab, Tabs } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../client';
import { ConfirmDialog } from '@tingly/ui';
import { needsUser } from './threadStatus';
import { threadOps } from './threadOps';
import { ThreadsView } from '../workspace/ThreadsView';
import { Library } from './Library';
import { collectLinks } from './LinksCard';
import { isOpenLink, ProjectLinks } from './ProjectLinks';
import { useNotify } from '../../hooks/useNotify';
import { readLocal, writeLocal } from '../../utils/storage';
import { NeedsYouView, needsYouCount } from './NeedsYouView';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

export type OverviewTab = 'needs' | 'threads' | 'library' | 'links';

/** What the Needs you tab shows and answers with, besides the threads the pane already has. */
export type NeedsYouProps = Omit<ComponentProps<typeof NeedsYouView>, 'threads' | 'selectedId' | 'onOpen'>;

const TAB_KEY = 'overview.tab';
const TABS: OverviewTab[] = ['needs', 'threads', 'library', 'links'];

/** The tab the user last picked, per browser. */
function storedTab(): OverviewTab | null {
    const v = readLocal(TAB_KEY) as OverviewTab | null;
    return v && TABS.includes(v) ? v : null;
}

export function OverviewPane({ projectId, threads, onOpen, onTasks, libraryKey, selectedId, initialTab, needs }: { projectId: string; threads: Thread[]; onOpen: (id: string) => void; /** Opens a thread's running tasks from its card's count pill, or all of them from the toolbar's chip. */ onTasks?: (threads: Thread[], anchor: HTMLElement) => void; libraryKey: number; selectedId?: string; /** Opens on this tab (a band window), without remembering it. */ initialTab?: OverviewTab; /** Given, the pane leads with the Needs you tab. */ needs?: NeedsYouProps }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const waiting = needs ? needsYouCount(needs.decisions, threads) : threads.filter((th) => needsUser(th.status)).length;
    const [picked, setPicked] = useState<OverviewTab | null>(() => initialTab ?? storedTab());
    // Before the user has ever picked one: Needs you while something waits
    // (the count can arrive after the first render), else Threads. Without
    // the Needs you props there is no such tab.
    const wanted = picked ?? (waiting > 0 ? 'needs' : 'threads');
    const tab = wanted === 'needs' && !needs ? 'threads' : wanted;
    const pick = (v: OverviewTab) => {
        setPicked(v);
        if (!initialTab) writeLocal(TAB_KEY, v);
    };
    // The bulk confirm: one dialog for the picked threads, then they are
    // resolved or archived one by one — each is re-checked server-side, and
    // one refusal does not stop the others.
    const [bulk, setBulk] = useState<{ action: 'resolve' | 'archive'; ids: string[] } | null>(null);
    const [acting, setActing] = useState(false);
    const openLinks = useMemo(() => collectLinks(threads).filter(isOpenLink).length, [threads]);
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
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            {/* Tabs only: a control of one view does not live in this row, where a narrow pane would squeeze it or a tab out. */}
            <Box sx={{ borderBottom: tab === 'library' ? 1 : 0, borderColor: 'divider' }}>
                <Tabs value={tab} onChange={(_, v) => pick(v)} variant="scrollable" scrollButtons="auto" sx={{ px: 1, minHeight: 44, '& .MuiTab-root': { minHeight: 44, minWidth: 0 } }}>
                    {needs && (
                        <Tab value="needs" aria-label={waiting > 0 ? t('needsYou.tabCount', { count: waiting }) : undefined}
                            label={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>
                                {t('needsYou.title')}
                                {waiting > 0 && <Box component="span" aria-hidden sx={{ px: 0.75, minWidth: 18, borderRadius: radius.pill, bgcolor: 'warning.main', color: 'warning.contrastText', fontSize: fontSizes.micro, fontWeight: 600, lineHeight: '18px', textAlign: 'center' }}>{waiting}</Box>}
                            </Box>} />
                    )}
                    {/* The waiting count is on Needs you when there is one; without it, Threads carries it as before. */}
                    <Tab value="threads" aria-label={!needs && waiting > 0 ? t('overview.threadsWaiting', { count: waiting }) : undefined}
                        label={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>
                            {t('overview.threads')}
                            {!needs && waiting > 0 && <Box component="span" aria-hidden sx={{ px: 0.75, minWidth: 18, borderRadius: radius.pill, bgcolor: 'warning.main', color: 'warning.contrastText', fontSize: fontSizes.micro, fontWeight: 600, lineHeight: '18px', textAlign: 'center' }}>{waiting}</Box>}
                        </Box>} />
                    <Tab value="library" label={t('overview.library')} />
                    <Tab value="links" aria-label={openLinks > 0 ? t('links.tabOpen', { count: openLinks }) : undefined}
                        label={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>
                            {t('links.title')}
                            {openLinks > 0 && <Box component="span" aria-hidden sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{openLinks}</Box>}
                        </Box>} />
                </Tabs>
            </Box>
            <Box sx={{ flex: 1, minHeight: 0, ...(tab === 'library' && { overflowY: 'auto', overflowX: 'hidden' }) }}>
                {tab === 'needs' && needs ? (
                    <NeedsYouView {...needs} threads={threads} selectedId={selectedId} onOpen={onOpen} />
                ) : tab === 'threads' ? (
                    <ThreadsView scope={projectId} threads={threads} selectedId={selectedId} onOpen={onOpen} onTasks={onTasks}
                        countLabel={(count) => t('overview.threadCount', { count })} empty={t('overview.noThreads')}
                        bulk={{
                            resolve: (ids) => setBulk({ action: 'resolve', ids }),
                            archive: (ids) => setBulk({ action: 'archive', ids }),
                        }} />
                ) : tab === 'links' ? <ProjectLinks projectId={projectId} threads={threads} onOpen={onOpen} />
                    : <Library key={projectId} projectId={projectId} refreshKey={libraryKey} />}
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

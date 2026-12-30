import { useEffect, useState } from 'react';
import { Box, Button, InputAdornment, Skeleton, Stack, Tab, Tabs, TextField, Typography } from '@mui/material';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { api, isFolder, onHost, unwrap, type Project, type ProjectSummary } from '../client';
import { Add, Folder, Search, Settings } from '../components/icons';
import { ProjectCard } from '../components/project/ProjectCard';
import { NewProjectDialog } from '../components/project/settings/NewProjectDialog';
import { ProjectDefaultsDialog } from '../components/project/settings/ProjectDefaultsDialog';
import { ProjectLeftoversDialog } from '../components/project/settings/ProjectLeftoversDialog';
import { timeAgo } from '../utils/format';
import { radius } from '@tingly/ui/theme/radius';
import { useNotify } from '../hooks/useNotify';
import { PROJECTS_CHANGED, useProjectsHost } from '../host/ProjectsHost';
import { useProjectList } from '../hooks/useProjectList';
import { orderProjects } from '../utils/projectOrder';
import { EmptyState, GuideButton, PageContainer, PageHeader, StepGuide, useDocumentTitle, useStepGuide } from '@tingly/ui';
import { space } from '@tingly/ui/theme/space';
import { fontWeights } from '@tingly/ui/theme/text';

// Search shows once a tab lists more projects than this.
const SEARCH_FROM = 6;

export default function ProjectsPage() {
    const { t, i18n } = useTranslation('projects');
    useDocumentTitle([t('workspace.title')]);
    const navigate = useNavigate();
    const notify = useNotify();
    const { onProjectsChanged: refresh, paths: routes, embedded } = useProjectsHost();
    const [tab, setTab] = useState<'active' | 'archived' | 'deleted'>('active');
    const [q, setQ] = useState('');
    const [many, setMany] = useState(false);
    const [projects, setProjects] = useState<ProjectSummary[] | null>(null);
    const [params, setParams] = useSearchParams();
    const [creating, setCreating] = useState(false);
    const [editingDefaults, setEditingDefaults] = useState(false);
    // What a new project starts from, read as the New project dialog opens.
    const [defaults, setDefaults] = useState<Project | null>(null);
    // ?new=1&host= creates it on a remote host (Tingly Box,
    // .design/remote-hosts.md D14): that host's defaults, directories and
    // project. Read with ?new / ?defaults, which the page then clears.
    const [host, setHost] = useState<string | undefined>(undefined);
    useEffect(() => {
        if (!creating) return;
        let alive = true;
        setDefaults(null);
        unwrap(api.GET('/api/v1/projects/defaults', onHost(host))).then((r) => { if (alive) setDefaults(r.defaults); }).catch(() => undefined);
        return () => { alive = false; };
    }, [creating, host]);
    // A newcomer (no active project yet) gets the guide open; anyone else can unfold it.
    const { projects: active } = useProjectList();
    const guide = useStepGuide(active && active.length === 0);
    const [deleted, setDeleted] = useState<Project[] | null>(null);
    // The project whose leftovers are open: right after a delete (?leftovers=<id>) or from the Deleted tab.
    const [leftovers, setLeftovers] = useState<string | null>(null);

    // The sidebar's "New project" lands here with ?new=1.
    useEffect(() => {
        if (params.get('new')) {
            setHost(params.get('host') || undefined);
            setCreating(true);
            setParams({}, { replace: true });
        }
        // The sidebar's gear lands here with ?defaults=1.
        if (params.get('defaults')) {
            setHost(params.get('host') || undefined);
            setEditingDefaults(true);
            setParams({}, { replace: true });
        }
        // A delete lands here with ?leftovers=<id>: what is left on disk.
        const id = params.get('leftovers');
        if (id) {
            setLeftovers(id);
            setParams({}, { replace: true });
        }
    }, [params, setParams]);

    // A star, pause or rename elsewhere (the sidebar, a project page) reports
    // a change: fetch again so the cards and their order follow.
    const [changed, setChanged] = useState(0);
    useEffect(() => {
        const bump = () => setChanged((n) => n + 1);
        window.addEventListener(PROJECTS_CHANGED, bump);
        return () => window.removeEventListener(PROJECTS_CHANGED, bump);
    }, []);

    const loadDeleted = () => unwrap(api.GET('/api/v1/projects/deleted'))
        .then((r) => setDeleted(r.projects))
        .catch((e: Error) => notify(e.message, 'error'));
    useEffect(() => {
        if (tab === 'deleted') void loadDeleted();
        // eslint-disable-next-line react-hooks/exhaustive-deps -- loads on entering the tab
    }, [tab]);

    const restore = async (id: string) => {
        try {
            const p = await unwrap(api.POST('/api/v1/projects/{id}/restore', { params: { path: { id } } }));
            notify(t('deletion.restored', { name: p.name }), 'success');
            setLeftovers(null);
            refresh();
            void loadDeleted();
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    useEffect(() => {
        if (tab === 'deleted') return;
        let alive = true;
        const timer = window.setTimeout(() => {
            unwrap(api.GET('/api/v1/projects', { params: { query: { q: q || undefined, archived: tab === 'archived' || undefined } } }))
                .then((r) => {
                    if (!alive) return;
                    // Folders live in the sidebar's Folders group, not here.
                    // Same order as the sidebar: starred first, paused last.
                    const list = orderProjects(r.projects.filter((p) => !isFolder(p)));
                    setProjects(list);
                    if (!q) setMany(list.length > SEARCH_FROM);
                })
                .catch((e: Error) => alive && notify(e.message, 'error'));
        }, q ? 200 : 0);
        return () => {
            alive = false;
            window.clearTimeout(timer);
        };
    }, [q, tab, notify, changed]);

    return (
        <Box sx={{ flex: 1, overflowY: 'auto' }}>
            {/* Standalone, the top-left corner belongs to the floating sidebar
                button; a host's layout keeps its own navigation clear. */}
            <PageContainer width="default" inset={embedded ? 'embedded' : 'standalone'}>
                <PageHeader
                    title={t('projects.title')}
                    subtitle={t('projects.intro')}
                    actions={<>
                        {guide.offer && <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('workspace.howItWorks')} hideLabel={t('workspace.hideGuide')} />}
                        <Button color="inherit" startIcon={<Settings />} onClick={() => { setHost(undefined); setEditingDefaults(true); }}>{t('projectDefaults.open')}</Button>
                        <Button variant="contained" startIcon={<Add />} onClick={() => { setHost(undefined); setCreating(true); }}>{t('projects.new')}</Button>
                    </>}
                    sx={{ mb: space.header }}
                />

                {guide.shown && <StepGuide steps={[1, 2, 3].map((n) => ({ text: t(`workspace.projectsStep${n}`), done: n === 1 && guide.offer }))} sx={{ mb: 3 }} />}

                <Box sx={{ display: 'flex', alignItems: 'center', gap: 2, mb: 3, borderBottom: 1, borderColor: 'divider' }}>
                    <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ flex: 1, minHeight: 40, '& .MuiTab-root': { minHeight: 40 } }}>
                        <Tab value="active" label={t('projects.tabActive')} />
                        <Tab value="archived" label={t('projects.tabArchived')} />
                        <Tab value="deleted" label={t('deletion.tabDeleted')} />
                    </Tabs>
                    {/* A handful of projects is read at a glance; search only once there are more. */}
                    {(many || q) && tab !== 'deleted' && (
                        <TextField size="small" placeholder={t('projects.search')} value={q} onChange={(e) => setQ(e.target.value)}
                            slotProps={{ input: { startAdornment: <InputAdornment position="start"><Search fontSize="small" /></InputAdornment> } }}
                            sx={{ width: { xs: 160, sm: 240 }, mb: 0.5 }} />
                    )}
                </Box>

                {tab === 'deleted' ? (
                    deleted === null ? <Skeleton variant="rounded" height={64} /> : deleted.length === 0 ? (
                        <EmptyState icon={<Folder />} title={t('deletion.noDeleted')} />
                    ) : (
                        <Stack spacing={1}>
                            {deleted.map((p) => (
                                <Box key={p.id} sx={{ display: 'flex', alignItems: 'center', gap: 1.5, border: 1, borderColor: 'divider', borderRadius: radius.card, px: 2, py: 1.5 }}>
                                    <Box sx={{ flex: 1, minWidth: 0 }}>
                                        <Typography sx={{ fontWeight: fontWeights.semibold }} noWrap>{p.name}</Typography>
                                        <Typography variant="body2" color="text.secondary">{t('deletion.deletedAt', { time: timeAgo(p.deleted_at, i18n.language) })}</Typography>
                                    </Box>
                                    <Button onClick={() => void restore(p.id)} color="inherit">{t('deletion.restore')}</Button>
                                    <Button variant="outlined" onClick={() => setLeftovers(p.id)}>{t('deletion.showLeftovers')}</Button>
                                </Box>
                            ))}
                        </Stack>
                    )
                ) : projects === null ? (
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr', lg: '1fr 1fr 1fr' }, gap: 2 }}>
                        {[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={150} />)}
                    </Box>
                ) : projects.length === 0 ? (
                    <EmptyState
                        icon={<Folder />}
                        title={q ? t('projects.noneFound') : tab === 'archived' ? t('projects.noArchived') : t('projects.emptyTitle')}
                        description={!q && tab === 'active' ? t('projects.emptyBody') : undefined}
                        primaryAction={!q && tab === 'active' ? { label: t('projects.new'), onClick: () => { setHost(undefined); setCreating(true); } } : undefined}
                    />
                ) : (
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr', lg: '1fr 1fr 1fr' }, gap: 2 }}>
                        {projects.map((p) => <ProjectCard key={p.id} p={p} />)}
                    </Box>
                )}
            </PageContainer>
            <ProjectLeftoversDialog projectId={leftovers} onClose={() => setLeftovers(null)} onRestore={leftovers ? () => void restore(leftovers) : undefined} />
            <NewProjectDialog
                host={host}
                defaults={defaults}
                onEditDefaults={() => setEditingDefaults(true)}
                open={creating}
                onClose={() => setCreating(false)}
                onCreate={async (v) => {
                    try {
                        const p = await unwrap(api.POST('/api/v1/projects', { body: v, ...onHost(host) }));
                        refresh();
                        navigate(routes.project(p.id));
                    } catch (e) {
                        notify((e as Error).message, 'error');
                        throw e;
                    }
                }}
            />
            <ProjectDefaultsDialog host={host} open={editingDefaults} onClose={() => setEditingDefaults(false)} onChanged={setDefaults} />
        </Box>
    );
}

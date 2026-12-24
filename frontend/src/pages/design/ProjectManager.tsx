import { useNotify } from '@/hooks/useNotify';
import { downloadBlob } from '@/utils/download';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import { ProjectPreview } from './ProjectPreview';
import { projectActions, type BackendCapabilities } from '@tingly-dev/tingly-design/contract';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { filterProjects, parseProjectSort, PROJECT_SORTS, ProjectList, ProjectTrash, NewProjectMenu, canCreateProject, createArchiveHelper, ArchiveError, type PortalError, type PortalExtraAction, type PortalTokens } from '@tingly-dev/tingly-design/react/portal';
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Box, Button, CircularProgress, MenuItem, Stack, Tab, Tabs, TextField, Typography, useMediaQuery } from '@mui/material';
import { useSearchParams } from 'react-router-dom';
import { getProjectKindInfo } from '@tingly-dev/tingly-design/kinds';
import { useTheme } from '@mui/material/styles';
import { useTranslation } from 'react-i18next';
import { type Kind, type Project } from '@/features/design/projects';

const projectIcon = (kind: Kind, size: number) => <ProjectIcon kind={kind} size={size} />;

// The kinds a Claude Design package can hold (tingly-design core's CLAUDE_DESIGN_KINDS).
const CLAUDE_DESIGN_KINDS: string[] = ['design', 'slides', 'design-system', 'dashboard'];
const CreateDialog = lazy(async () => {
    const [sdk] = await Promise.all([
        import('@tingly-dev/tingly-design/react/create'),
        import('@tingly-dev/tingly-design/styles.css'),
    ]);
    return { default: sdk.DesignCreateProjectDialog };
});

type Deleted = Awaited<ReturnType<DesignClient['trash']>>[number];
interface Props {
    view?: 'all' | 'new' | 'trash';
    switchView?: (trash: boolean) => void;
    api: DesignClient;
    projects: Project[];
    capabilities?: BackendCapabilities;
    open: (name: string) => void;
    refresh: () => Promise<void>;
}

// TB owns the page, its words for errors and notes, confirmation and navigation; the SDK's
// portal blocks draw the list, trash and kind picker and run the calls.
export function ProjectManager({ api, projects, capabilities, open, refresh, view = 'all', switchView }: Props) {
    const { t, i18n } = useTranslation();
    const theme = useTheme();
    const phone = useMediaQuery(theme.breakpoints.down('sm'));
    const notify = useNotify();
    const [creation, setCreation] = useState<{ kind: Kind; name: string }>();
    const [trash, setTrash] = useState<Deleted[] | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [asking, setAsking] = useState<{ project: Project; answer: (yes: boolean) => void }>();
    // Tab, search and sort live in the address (?tab=&q=&sort=), like Tingly Design's own launcher.
    const [params, setParams] = useSearchParams();
    const tab = params.get('tab') ?? 'all';
    const query = params.get('q') ?? '';
    const sort = parseProjectSort(params.get('sort') ?? 'modified');
    const setView = (key: string, value: string, fallback: string) => setParams(prev => {
        const next = new URLSearchParams(prev);
        if (value === fallback) next.delete(key); else next.set(key, value);
        return next;
    }, { replace: true });
    const kindName = (kind: Kind) => getProjectKindInfo(kind, { locale: i18n.language }).label;
    const present = useMemo(() => [...new Set(projects.map(p => p.kind))], [projects]);
    const shown = useMemo(() => filterProjects(projects as unknown as Parameters<typeof filterProjects>[0], {
        kind: present.includes(tab as Kind) ? tab as Kind : 'all', query, sort, kindName: kind => kindName(kind as Kind),
    }) as unknown as Project[], [projects, present, tab, query, sort, i18n.language]);
    const active = useRef(true);
    useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
    const label = (key: string) => t(`designWorkspace.${key}`);
    const locale = i18n.language;
    // TB requires explicit grants even for older servers without a capability map.
    const actions = useMemo(() => projectActions(api, { backendCapabilities: capabilities ?? {} }), [api, capabilities]);
    const archive = useMemo(() => createArchiveHelper(api, { capabilities: capabilities ?? {}, newName: () => crypto.randomUUID() }), [api, capabilities]);
    const { trash: listTrash, restore } = actions;
    const canCreate = canCreateProject(capabilities ?? {});
    const inTrash = !!listTrash && view === 'trash';
    const tokens = useMemo<PortalTokens>(() => ({
        bg: theme.palette.background.default, paper: theme.palette.background.paper, hover: theme.palette.action.hover,
        text: theme.palette.text.primary, 'text-2': theme.palette.text.secondary, line: theme.palette.divider,
        primary: theme.palette.primary.main, danger: theme.palette.error.main, focus: theme.palette.primary.main,
        radius: `${theme.shape.borderRadius}px`, font: theme.typography.fontFamily, 'font-size': String(theme.typography.body2.fontSize),
        z: String(theme.zIndex.modal),
    }), [theme]);
    const look = { locale, tokens, icon: projectIcon };

    const loadTrash = useCallback(async () => {
        if (!listTrash) return;
        try {
            const list = await listTrash();
            if (active.current) setTrash(list);
        } catch { if (active.current) setError('actionError'); }
    }, [listTrash]);
    useEffect(() => { if (inTrash) void loadTrash(); }, [inTrash, loadTrash]);
    // A change the server accepted is never repeated: a failed reload only offers another reload.
    const settle = async (name?: string) => {
        if (!active.current) return;
        setError('');
        try { await refresh(); } catch { if (active.current) setError('refreshError'); }
        if (inTrash) await loadTrash();
        if (active.current && name) open(name);
    };
    const failed = (err: Pick<PortalError, 'status'>) => { if (active.current) setError(err.status === 409 ? 'conflict' : 'actionError'); };
    // The helper's own refusals carry a key; a 400 from the server means the ZIP is not a project it can read.
    const refused = (err: unknown) => {
        if (!active.current) return;
        const key = err instanceof ArchiveError ? err.key : undefined;
        const status = (err as { status?: number }).status;
        setError(key ?? (status === 400 ? 'importInvalid' : status === 409 ? 'conflict' : 'actionError'));
    };
    const download = async (project: Project, full = false) => {
        if (busy || !(full ? archive.can.exportFull : archive.can.exportZip)) return;
        setBusy(true);
        setError('');
        try {
            // The helper names the file after the title, and only falls back to the folder (a UUID in TB) when there is none.
            const { blob, filename } = await archive.exportZip(project.name, { title: project.title, full });
            downloadBlob(blob, filename);
        } catch (err) { failed(err as PortalError); } finally { if (active.current) setBusy(false); }
    };
    // A package Claude Design opens; what does not carry over is listed after the save.
    const downloadClaudeDesign = async (project: Project) => {
        if (busy || !archive.can.exportClaudeDesign) return;
        setBusy(true);
        setError('');
        try {
            const { blob, filename, notes } = await archive.exportClaudeDesign(project.name, { title: project.title });
            downloadBlob(blob, filename);
            if (notes.length && active.current) notify.warning(label('claudeDesignNotes'));
        } catch (err) { failed(err as PortalError); } finally { if (active.current) setBusy(false); }
    };
    // The full ZIP adds the project's local state (change log, installed design systems).
    const extraActions = (project: Project): PortalExtraAction[] => [
        ...(archive.can.exportZip ? [{ id: 'zip', label: label('archive'), disabled: busy, onSelect: () => void download(project) }] : []),
        ...(archive.can.exportFull ? [{ id: 'zip-full', label: label('archiveFull'), disabled: busy, onSelect: () => void download(project, true) }] : []),
        ...(archive.can.exportClaudeDesign && CLAUDE_DESIGN_KINDS.includes(project.kind)
            ? [{ id: 'claude-design', label: label('claudeDesign'), disabled: busy, onSelect: () => void downloadClaudeDesign(project) }] : []),
    ];
    const importFile = async (file: File) => {
        if (busy || !archive.can.import) return;
        setBusy(true);
        setError('');
        try {
            const result = await archive.importFile(file);
            const words = result.notes.map(note => note.key === 'archiveFilesSkipped'
                ? t('designWorkspace.archiveFilesSkipped', { count: Number((note as { params?: { count?: number } }).params?.count ?? 0) })
                : ['archiveJournalSkipped', 'archiveSystemsSkipped'].includes(note.key) ? label(note.key) : label('archivePartial'));
            if (words.length && active.current) notify.warning([...new Set(words)].join(' '));
            await settle(result.name);
        } catch (err) { refused(err); } finally { if (active.current) setBusy(false); }
    };
    const confirm = ({ project }: { project: Project }) => new Promise<boolean>(answer => setAsking({ project, answer }));
    const answer = (yes: boolean) => { asking?.answer(yes); setAsking(undefined); };

    return <Stack spacing={2} sx={{ maxWidth: 1120, mx: 'auto', py: { xs: 2, sm: 4 }, px: 2 }}>
        <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', gap: 1, flexWrap: 'wrap' }}>
            <Typography variant="h5">{label(inTrash ? 'trash' : view === 'new' ? 'new' : 'projects')}</Typography>
            <Stack direction="row" spacing={1}>
                {!inTrash && archive.can.import && <Button component="label" disabled={busy}>
                    {label('importArchive')}
                    <input hidden type="file" accept={archive.accept} disabled={busy} onChange={event => {
                        const file = event.target.files?.[0];
                        event.target.value = '';
                        if (file) void importFile(file);
                    }} />
                </Button>}
                {listTrash && switchView && <Button disabled={busy} onClick={() => switchView(!inTrash)}>{label(inTrash ? 'projects' : 'trash')}</Button>}
            </Stack>
        </Stack>
        {error && <Alert severity="error" action={error === 'refreshError' ? <Button onClick={() => void settle()}>{label('retry')}</Button> : undefined}>{label(error)}</Alert>}
        {((view === 'trash' && !listTrash) || (view === 'new' && !canCreate)) && <Alert severity="info">{label('unavailable')}</Alert>}
        {inTrash ? trash && <ProjectTrash {...look} items={trash} actions={{ restore }} busy={busy}
            onChanged={change => void settle(change.name)} onError={failed} />
        : <>
            <Box sx={{ '& .tdp-chips': { display: 'flex', flexWrap: 'wrap', justifyContent: 'center' }, '& .tdp-chip': { flex: '0 0 auto' } }}>
                <NewProjectMenu {...look} variant="chips" capabilities={capabilities ?? {}} disabled={busy || !!creation} onSelect={kind => {
                    setError('');
                    setCreation({ kind, name: crypto.randomUUID() });
                }} />
            </Box>
            {creation && <Suspense fallback={<CircularProgress size={24} />}>
                <CreateDialog client={api} initialKind={creation.kind} projectName={creation.name}
                    language={locale.split('-')[0] === 'zh' ? 'zh' : 'en'}
                    onCancel={() => setCreation(undefined)}
                    onCreated={name => {
                        if (!active.current) return;
                        setCreation(undefined);
                        // The SDK already wrote the project. A failed refresh must never replay the POST.
                        void settle(name);
                    }} />
            </Suspense>}
            {view !== 'new' && projects.length > 0 && <Stack spacing={1.5} sx={{ alignItems: 'center' }}>
                <Tabs value={present.includes(tab as Kind) ? tab : 'all'} onChange={(_, v: string) => setView('tab', v, 'all')} variant="scrollable" scrollButtons="auto"
                    aria-label={label('filterKind')} sx={{ maxWidth: '100%', minHeight: 36, '& .MuiTab-root': { minHeight: 36, py: 0 }, '& .MuiTabs-flexContainer': { justifyContent: 'center' } }}>
                    <Tab value="all" label={`${label('allKinds')} ${projects.length}`} />
                    {present.map(kind => <Tab key={kind} value={kind} label={`${kindName(kind)} ${projects.filter(p => p.kind === kind).length}`} />)}
                </Tabs>
                <Stack direction="row" spacing={1.5} sx={{ width: '100%', maxWidth: 520 }}>
                    <TextField size="small" type="search" value={query} onChange={e => setView('q', e.target.value, '')} fullWidth
                        placeholder={label('search')} slotProps={{ htmlInput: { 'aria-label': label('search') } }} />
                    <TextField select size="small" value={sort} onChange={e => setView('sort', e.target.value, 'modified')}
                        slotProps={{ htmlInput: { 'aria-label': label('sortLabel') } }} sx={{ minWidth: 150, flexShrink: 0 }}>
                        {PROJECT_SORTS.map(key => <MenuItem key={key} value={key}>{label(`sort_${key}`)}</MenuItem>)}
                    </TextField>
                </Stack>
            </Stack>}
            {view !== 'new' && projects.length > 0 && shown.length === 0 && <Typography color="text.secondary">{label('noMatch')}</Typography>}
            {view !== 'new' && <ProjectList {...look} projects={shown} view={phone ? 'list' : 'grid'} previews="visible"
                renderPreview={project => <ProjectPreview project={project} api={api} />}
                onOpen={project => open(project.name)} actions={actions} extraActions={extraActions} busy={busy}
                newName={() => crypto.randomUUID()} confirm={confirm}
                onChanged={change => void settle(change.type === 'duplicated' ? change.name : undefined)} onError={failed} />}
        </>}
        <ConfirmDialog open={!!asking} title={label('move')} description={asking?.project.title}
            confirmLabel={label('move')} cancelLabel={t('common.cancel')} confirmColor="error"
            onClose={() => answer(false)} onConfirm={() => answer(true)} />
    </Stack>;
}

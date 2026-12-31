import { useNotify } from '@/hooks/useNotify';
import { downloadBlob } from '@/utils/download';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { ProjectIcon } from './ProjectIcon';
import { ProjectPreview } from './ProjectPreview';
import { projectActions, type BackendCapabilities } from '@tingly-dev/tingly-design/contract';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { filterProjects, parseProjectSort, ProjectToolbar, ProjectList, ProjectTrash, NewProjectMenu, canCreateProject, createArchiveHelper, ArchiveError, type PortalError, type PortalExtraAction, type PortalTokens } from '@tingly-dev/tingly-design/react/portal';
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Button, CircularProgress, Menu, Stack, Typography } from '@mui/material';
import { Add, Delete, FileUpload } from '@/components/icons';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import PageHeader from '@tingly/ui/components/PageHeader';
import { useLocation, useSearchParams } from 'react-router-dom';
import { getProjectKindInfo } from '@tingly-dev/tingly-design/kinds';
import { useTheme } from '@mui/material/styles';
import { useTranslation } from 'react-i18next';
import { kinds, type Kind, type Project } from '@/services/designProjects';
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { motion } from '@tingly/ui/theme/motion';
import { radiusPx } from '@tingly/ui/theme/radius';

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
    const notify = useNotify();
    const [trash, setTrash] = useState<Deleted[] | null>(null);
    const [newAnchor, setNewAnchor] = useState<HTMLElement | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [asking, setAsking] = useState<{ project: Project; answer: (yes: boolean) => void }>();
    // Tab, search and sort live in the address (?tab=&q=&sort=), like Tingly Design's own launcher.
    const location = useLocation();
    const searchInput = useRef<HTMLInputElement>(null);
    const focusSearch = location.state?.focusSearch === true;
    useEffect(() => {
        if (focusSearch) {
            searchInput.current?.focus();
            searchInput.current?.select();
        }
    }, [focusSearch, location.key]);
    const [params, setParams] = useSearchParams();
    // `/design/new/blank?kind=` (the Image start page's design cards) opens that kind's dialog at once.
    const [creation, setCreation] = useState<{ kind: Kind } | undefined>(() => {
        const kind = params.get('kind');
        return view === 'new' && (kinds as readonly string[]).includes(kind ?? '') ? { kind: kind as Kind } : undefined;
    });
    const tab = (kinds as readonly string[]).includes(params.get('tab') ?? '') ? params.get('tab') as Kind : 'all';
    const query = params.get('q') ?? '';
    const sort = parseProjectSort(params.get('sort') ?? 'modified');
    const setView = (key: string, value: string, fallback: string) => setParams(prev => {
        const next = new URLSearchParams(prev);
        if (value === fallback) next.delete(key); else next.set(key, value);
        return next;
    }, { replace: true });
    const kindName = (kind: Kind) => getProjectKindInfo(kind, { locale: i18n.language }).label;
    const view_ = params.get('view') === 'grid' ? 'grid' : 'list';
    const counts = useMemo(() => {
        const next: Record<string, number> = { all: projects.length };
        for (const p of projects) next[p.kind] = (next[p.kind] ?? 0) + 1;
        return next;
    }, [projects]);
    const shown = useMemo(() => filterProjects(projects as unknown as Parameters<typeof filterProjects>[0], {
        kind: tab as Kind | 'all', query, sort, kindName: kind => kindName(kind as Kind),
    }) as unknown as Project[], [projects, tab, query, sort, i18n.language]);
    const active = useRef(true);
    useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
    const label = (key: string) => t(`designWorkspace.${key}`);
    const locale = i18n.language;
    // TB requires explicit grants even for older servers without a capability map.
    const actions = useMemo(() => projectActions(api, { backendCapabilities: capabilities ?? {} }), [api, capabilities]);
    // Folder names follow tingly-design's own rules, shared with standalone TD on ~/.tingly-design/projects:
    // a new project is named from its title by the create dialog, a copy and an import by the server
    // (`<name>-copy`, the archive's name, `-2`… when taken). Older UUID-named projects keep their folders.
    const archive = useMemo(() => createArchiveHelper(api, { capabilities: capabilities ?? {} }), [api, capabilities]);
    const { trash: listTrash, restore } = actions;
    const canCreate = canCreateProject(capabilities ?? {});
    const inTrash = !!listTrash && view === 'trash';
    const tokens = useMemo<PortalTokens>(() => ({
        bg: theme.palette.background.paper, paper: theme.palette.background.paper, hover: theme.palette.action.hover,
        text: theme.palette.text.primary, 'text-2': theme.palette.text.secondary, 'text-3': theme.palette.text.disabled, line: theme.palette.divider,
        primary: theme.palette.primary.main, danger: theme.palette.error.main, focus: theme.palette.primary.main,
        radius: `${radiusPx.row}px`, font: theme.typography.fontFamily, mono: fontMono, 'font-size': String(theme.typography.body2.fontSize),
        'radius-card': `${radiusPx.card}px`, 'radius-row': `${radiusPx.row}px`, 'radius-chip': `${radiusPx.chip}px`,
        'font-size-micro': fontSizes.micro, 'font-size-sm': fontSizes.sm, 'font-size-md': fontSizes.md, 'font-size-base': fontSizes.base,
        'motion-fast': `${motion.duration.fast}ms`, ease: motion.easing.standard,
        z: String(Z_INDEX.modal),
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

    const newButton = canCreate && view !== 'new' && !inTrash && <Button variant="contained" size="small" startIcon={<Add />} disabled={busy || !!creation}
        aria-haspopup="menu" aria-expanded={!!newAnchor} onClick={event => setNewAnchor(event.currentTarget)}>{label('new')}</Button>;
    return <PageLayout loading={false}><Stack spacing={2.5}>
        <PageHeader
            title={label(inTrash ? 'trash' : view === 'new' ? 'new' : 'title')}
            subtitle={inTrash ? label('trashHint') : view === 'new' ? undefined : t('designWorkspace.subtitle', { count: projects.length })}
            actions={<Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                {!inTrash && archive.can.import && <Button component="label" size="small" variant="outlined" startIcon={<FileUpload />} disabled={busy}>
                    {label('importArchive')}
                    <input hidden type="file" accept={archive.accept} disabled={busy} onChange={event => {
                        const file = event.target.files?.[0];
                        event.target.value = '';
                        if (file) void importFile(file);
                    }} />
                </Button>}
                {listTrash && switchView && <Button size="small" variant="outlined" disabled={busy} startIcon={inTrash ? undefined : <Delete />}
                    onClick={() => switchView(!inTrash)}>{label(inTrash ? 'projects' : 'trash')}</Button>}
                {newButton}
            </Stack>}
        />
        <Menu anchorEl={newAnchor} open={!!newAnchor} onClose={() => setNewAnchor(null)} slotProps={{ list: { sx: { p: 0 } } }}>
            <NewProjectMenu {...look} variant="menu" capabilities={capabilities ?? {}} disabled={busy || !!creation} onSelect={kind => {
                setNewAnchor(null);
                setError('');
                setCreation({ kind });
            }} />
        </Menu>
        {error && <Alert severity="error" action={error === 'refreshError' ? <Button onClick={() => void settle()}>{label('retry')}</Button> : undefined}>{label(error)}</Alert>}
        {((view === 'trash' && !listTrash) || (view === 'new' && !canCreate)) && <Alert severity="info">{label('unavailable')}</Alert>}
        {inTrash ? trash && <ProjectTrash {...look} items={trash} actions={{ restore }} busy={busy}
            onChanged={change => void settle(change.name)} onError={failed} />
        : <>
            {view === 'new' && <NewProjectMenu {...look} variant="cards" capabilities={capabilities ?? {}} disabled={busy || !!creation} onSelect={kind => {
                setError('');
                setCreation({ kind });
            }} />}
            {creation && <Suspense fallback={<CircularProgress size={24} />}>
                <CreateDialog client={api} initialKind={creation.kind}
                    language={locale.split('-')[0] === 'zh' ? 'zh' : 'en'}
                    onCancel={() => setCreation(undefined)}
                    onCreated={name => {
                        if (!active.current) return;
                        setCreation(undefined);
                        // The SDK already wrote the project. A failed refresh must never replay the POST.
                        void settle(name);
                    }} />
            </Suspense>}
            {view !== 'new' && (projects.length > 0 || focusSearch || query) && <ProjectToolbar {...look} searchRef={searchInput} tab={tab} onTab={next => setView('tab', next, 'all')} counts={counts}
                query={query} onQuery={next => setView('q', next, '')} sort={sort} onSort={next => setView('sort', next, 'modified')}
                view={view_} onView={next => setView('view', next, 'list')} shortcut={!creation && !asking} disabled={busy} />}
            {view !== 'new' && projects.length > 0 && shown.length === 0 && <Typography color="text.secondary">{label('noMatch')}</Typography>}
            {view !== 'new' && <ProjectList {...look} projects={shown} view={view_} previews="visible"
                renderPreview={project => <ProjectPreview project={project} api={api} />}
                onOpen={project => open(project.name)} actions={actions} extraActions={extraActions} busy={busy}
                confirm={confirm}
                onChanged={change => void settle(change.type === 'duplicated' ? change.name : undefined)} onError={failed} />}
        </>}
        <ConfirmDialog open={!!asking} title={label('move')} description={asking?.project.title}
            confirmLabel={label('move')} cancelLabel={t('common.cancel')} confirmColor="error"
            onClose={() => answer(false)} onConfirm={() => answer(true)} />
    </Stack></PageLayout>;
}

import { downloadBlob, slugify } from '@/utils/download';
import { useNotify } from '@/hooks/useNotify';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import { ProjectPreview } from './ProjectPreview';
import { projectActions, backendSupports, type BackendCapabilities } from '@tingly-dev/tingly-design/contract';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Box, Button, Card, CardActionArea, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItem, ListItemText, CircularProgress, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { ProjectKindCards } from './ProjectKindCards';
import { type Kind, type Project } from '@/features/design/projects';

const CreateDialog = lazy(async () => {
    const [sdk] = await Promise.all([
        import('@tingly-dev/tingly-design/react/create'),
        import('@tingly-dev/tingly-design/styles.css'),
    ]);
    return { default: sdk.DesignCreateProjectDialog };
});

type Deleted = Project & { id: string; deletedAt: string };
type Destination = { name: string };
interface Props {
    view?: 'all' | 'new' | 'trash';
    switchView?: (trash: boolean) => void;
    api: DesignClient;
    projects: Project[];
    capabilities?: BackendCapabilities;
    open: (name: string) => void;
    refresh: () => Promise<void>;
}

export function ProjectManager({ api, projects, capabilities, open, refresh, view = 'all', switchView }: Props) {
    const { t, i18n } = useTranslation();
    const [creation, setCreation] = useState<{ kind: Kind; name: string }>();
    const [draft, setDraft] = useState('');
    const [dialog, setDialog] = useState<{ action: 'rename' | 'move'; project: Project }>();
    const [trash, setTrash] = useState<Deleted[] | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const active = useRef(true);
    useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
    const label = (key: string) => t(`designWorkspace.${key}`);
    // TB requires explicit grants even for older servers without a capability map.
    const actions = useMemo(() => projectActions(api, { backendCapabilities: capabilities ?? {} }), [api, capabilities]);
    const { trash: listTrash, restore } = actions;
    const canCreate = !!capabilities && backendSupports(capabilities, 'write') && backendSupports(capabilities, 'createProject');
    const notify = useNotify();
    const canDownload = !!capabilities && backendSupports(capabilities, 'archive');
    const canDownloadFull = !!capabilities && backendSupports(capabilities, 'archiveFull');
    const canImport = canCreate && backendSupports(capabilities, 'importArchive');
    const allowed = !!listTrash;
    const inTrash = allowed && (view === 'trash' || trash !== null);
    useEffect(() => {
        if (view !== 'trash' || !listTrash) return;
        let current = true;
        void listTrash().then(list => { if (current) setTrash(list); }, () => { if (current) setError('actionError'); });
        return () => { current = false; };
    }, [view, listTrash]);
    const close = () => { setDialog(undefined); setError(''); };
    const run = async (operation: () => Promise<Destination | void>, mutation = true) => {
        if (busy) return;
        setBusy(true);
        setError('');
        try {
            const result = await operation();
            if (!active.current || !mutation) return;
            close();
            if (inTrash) setTrash(null);
            // Never retry a successful mutation just because the list failed to reload.
            try { await refresh(); } catch { setError('refreshError'); }
            if (active.current && result) open(result.name);
        } catch (err) {
            setError((err as { status?: number })?.status === 409 ? 'conflict' : 'actionError');
        } finally { setBusy(false); }
    };
    const download = (project: Project, full: boolean) => run(async () => {
        if (full ? !canDownloadFull : !canDownload) return;
        const blob = await api.archive(project.name, full);
        downloadBlob(blob, `${slugify(project.title) || project.name}.zip`);
    }, false);
    const importZip = (file: File) => run(async () => {
        if (!canImport) return;
        const result = await api.importArchive(file, crypto.randomUUID());
        const warnings = result.notes.map(note => {
            switch (note.key) {
                case 'archiveJournalSkipped': return label('archiveJournalSkipped');
                case 'archiveSystemsSkipped': return label('archiveSystemsSkipped');
                case 'archiveFilesSkipped': return t('designWorkspace.archiveFilesSkipped', { count: note.params.count });
                default: return label('archivePartial');
            }
        });
        if (warnings.length && active.current) notify.warning([...new Set(warnings)].join(' '));
        return { name: result.name };
    });
    const submitDialog = () => {
        if (!dialog) return;
        const { action, project } = dialog;
        const { rename, remove } = actions.forProject(project);
        if (action === 'rename' && rename && draft.trim()) {
            void run(async () => { await rename(draft); });
        } else if (action === 'move' && remove) {
            void run(async () => { await remove(); });
        }
    };
    const failure = error && <Alert severity="error" action={error === 'refreshError' ?
        <Button onClick={() => void run(refresh, false)}>{label('retry')}</Button> : undefined}>{label(error)}</Alert>;
    const row = (p: Project) => <ListItemText primary={p.title || p.name} secondary={`${label(p.kind)} · ${p.name}`} sx={{ overflowWrap: 'anywhere' }} />;
    return <Stack spacing={2} sx={{ maxWidth: 1120, mx: 'auto', py: 4, px: 2 }}>
        <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
            <Typography variant="h5">{label(inTrash ? 'trash' : view === 'new' ? 'new' : 'projects')}</Typography>
            <Stack direction="row" spacing={1}>
            {!inTrash && canImport && <Button component="label" disabled={busy}>
                {label('importArchive')}
                <input hidden type="file" accept=".zip" disabled={busy} onChange={event => {
                    const file = event.target.files?.[0];
                    event.target.value = '';
                    if (file) void importZip(file);
                }} />
            </Button>}
            {listTrash && <Button disabled={busy} onClick={() => {
                if (switchView) return switchView(!inTrash);
                if (inTrash) { setTrash(null); setError(''); }
                else void run(async () => setTrash(await listTrash()), false);
            }}>{label(inTrash ? 'projects' : 'trash')}</Button>}
            </Stack>
        </Stack>
        {!dialog && failure}
        {((view === 'trash' && !allowed) || (view === 'new' && !canCreate)) && <Alert severity="info">{label('unavailable')}</Alert>}
        {inTrash ? <List>
            {trash?.length === 0 && <Typography color="text.secondary">{label('emptyTrash')}</Typography>}
            {trash?.map(p => <ListItem key={p.id} divider>
                {row(p)}
                {restore && <Button disabled={busy} onClick={() => void run(() => restore(p.id))}>{label('restore')}</Button>}
            </ListItem>)}
        </List> : <>
            {canCreate && <>
                <ProjectKindCards disabled={busy || !!creation} onChoose={kind => {
                    setError('');
                    setCreation({ kind, name: crypto.randomUUID() });
                }} />
                {creation && <Suspense fallback={<CircularProgress size={24} />}>
                    <CreateDialog client={api} initialKind={creation.kind} projectName={creation.name}
                        language={i18n.language.split('-')[0] === 'zh' ? 'zh' : 'en'}
                        onCancel={() => setCreation(undefined)}
                        onCreated={name => {
                            if (!active.current) return;
                            setCreation(undefined);
                            // The SDK already wrote the project. A failed refresh must never replay the POST.
                            void run(async () => ({ name }));
                        }} />
                </Suspense>}
            </>}
            {view !== 'new' && <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 280px), 1fr))' }}>
                {projects.map(p => {
                    const { rename, duplicate, remove } = actions.forProject(p);
                    return <Card key={p.name} variant="outlined" sx={{ minWidth: 0 }}>
                        <CardActionArea disabled={busy} onClick={() => open(p.name)}>
                            <ProjectPreview project={p} api={api} />
                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 1.5, py: 1 }}>
                                <ProjectIcon kind={p.kind} />
                                <Typography noWrap variant="subtitle2" title={p.name} sx={{ flex: 1 }}>{p.title || p.name}</Typography>
                                <Typography variant="caption" color="text.secondary">{label(p.kind)}</Typography>
                            </Stack>
                        </CardActionArea>
                        <Stack direction="row" sx={{ flexWrap: 'wrap', px: 0.5, pb: 0.5, '& button': { typography: 'caption' } }}>
                            {rename && <Button disabled={busy} onClick={() => { close(); setDraft(p.title); setDialog({ action: 'rename', project: p }); }}>{label('rename')}</Button>}
                            {duplicate && <Button disabled={busy} onClick={() => void run(duplicate)}>{label('duplicate')}</Button>}
                            {canDownload && <Button disabled={busy} onClick={() => void download(p, false)}>{label('archive')}</Button>}
                            {canDownloadFull && <Button disabled={busy} onClick={() => void download(p, true)}>{label('archiveFull')}</Button>}
                            {remove && <Button disabled={busy} color="error" onClick={() => { close(); setDialog({ action: 'move', project: p }); }}>{label('move')}</Button>}
                        </Stack>
                    </Card>;
                })}
            </Box>}
        </>}
        <Dialog open={!!dialog} onClose={busy ? undefined : close} fullWidth maxWidth="xs">
            {dialog && <>
                <DialogTitle>{label(dialog.action)}</DialogTitle>
                <DialogContent>
                    {failure}
                    {dialog.action === 'rename' ? <TextField autoFocus fullWidth margin="normal" disabled={busy} label={label('name')} value={draft} onChange={e => setDraft(e.target.value)} /> : row(dialog.project)}
                </DialogContent>
                <DialogActions>
                    <Button disabled={busy} onClick={close}>{t('common.cancel')}</Button>
                    <Button color={dialog.action === 'move' ? 'error' : 'primary'} disabled={busy || (dialog.action === 'rename' && !draft.trim())} onClick={submitDialog}>{label(dialog.action === 'move' ? 'move' : 'save')}</Button>
                </DialogActions>
            </>}
        </Dialog>
    </Stack>;
}

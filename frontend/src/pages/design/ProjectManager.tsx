import { ProjectIcon } from '@/features/design/ProjectIcon';
import { ProjectPreview } from './ProjectPreview';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { useEffect, useRef, useState } from 'react';
import { Alert, Box, Button, Card, CardActionArea, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItem, ListItemText, MenuItem, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { kinds, type Kind, type Project } from '@/features/design/projects';

export type Capability = 'createProject' | 'renameProject' | 'duplicateProject' | 'trashProject' | 'trash' | 'restoreTrashed';
type Deleted = Project & { id: string; deletedAt: string };
type Destination = { name: string };
interface Props {
    view?: 'all' | 'new' | 'trash';
    switchView?: (trash: boolean) => void;
    api: {
        files: DesignClient['files'];
        createProject(name: string, title: string, kind: Kind): Promise<Destination>;
        patchProject(name: string, patch: { title: string }): Promise<unknown>;
        duplicateProject(name: string): Promise<Destination>;
        trashProject(name: string): Promise<unknown>;
        trash(): Promise<Deleted[]>;
        restoreTrashed(id: string): Promise<Destination>;
    };
    projects: Project[];
    can: (key: Capability) => boolean;
    open: (name: string) => void;
    refresh: () => Promise<void>;
}

export function ProjectManager({ api, projects, can, open, refresh, view = 'all', switchView }: Props) {
    const { t } = useTranslation();
    const [kind, setKind] = useState<Kind>('design');
    const [title, setTitle] = useState('');
    const [draft, setDraft] = useState('');
    const [dialog, setDialog] = useState<{ action: 'rename' | 'move'; project: Project }>();
    const [trash, setTrash] = useState<Deleted[] | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const active = useRef(true);
    useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
    const label = (key: string) => t(`designWorkspace.${key}`);
    const allowed = can('trash');
    const inTrash = allowed && (view === 'trash' || trash !== null);
    useEffect(() => {
        if (view !== 'trash' || !allowed) return;
        let current = true;
        void api.trash().then(list => { if (current) setTrash(list); }, () => { if (current) setError('actionError'); });
        return () => { current = false; };
    }, [view, allowed, api]);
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
    const submitDialog = () => {
        if (!dialog) return;
        const { action, project } = dialog;
        if (action === 'rename' && can('renameProject') && draft.trim()) {
            void run(async () => { await api.patchProject(project.name, { title: draft.trim() }); });
        } else if (action === 'move' && can('trashProject')) {
            void run(async () => { await api.trashProject(project.name); });
        }
    };
    const failure = error && <Alert severity="error" action={error === 'refreshError' ?
        <Button onClick={() => void run(refresh, false)}>{label('retry')}</Button> : undefined}>{label(error)}</Alert>;
    const row = (p: Project) => <ListItemText primary={p.title || p.name} secondary={`${label(p.kind)} · ${p.name}`} sx={{ overflowWrap: 'anywhere' }} />;
    return <Stack spacing={2} sx={{ maxWidth: 1120, mx: 'auto', py: 4, px: 2 }}>
        <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
            <Typography variant="h5">{label(inTrash ? 'trash' : view === 'new' ? 'new' : 'projects')}</Typography>
            {can('trash') && <Button disabled={busy} onClick={() => {
                if (switchView) return switchView(!inTrash);
                if (inTrash) { setTrash(null); setError(''); }
                else void run(async () => setTrash(await api.trash()), false);
            }}>{label(inTrash ? 'projects' : 'trash')}</Button>}
        </Stack>
        {!dialog && failure}
        {((view === 'trash' && !allowed) || (view === 'new' && !can('createProject'))) && <Alert severity="info">{label('unavailable')}</Alert>}
        {inTrash ? <List>
            {trash?.length === 0 && <Typography color="text.secondary">{label('emptyTrash')}</Typography>}
            {trash?.map(p => <ListItem key={p.id} divider>
                {row(p)}
                {can('restoreTrashed') && <Button disabled={busy} onClick={() => void run(() => api.restoreTrashed(p.id))}>{label('restore')}</Button>}
            </ListItem>)}
        </List> : <>
            {can('createProject') && <Stack component="form" direction={{ xs: 'column', sm: 'row' }} spacing={1} onSubmit={event => {
                event.preventDefault();
                if (title.trim()) void run(() => api.createProject(crypto.randomUUID(), title.trim(), kind));
            }}>
                <TextField select size="small" label={label('kind')} value={kind} disabled={busy} sx={{ minWidth: 170 }} onChange={event => setKind(event.target.value as Kind)}>
                    {kinds.map(k => <MenuItem key={k} value={k}>{label(k)}</MenuItem>)}
                </TextField>
                <TextField autoFocus={view === 'new'} fullWidth size="small" label={label('name')} value={title} disabled={busy} onChange={event => setTitle(event.target.value)} />
                <Button variant="contained" type="submit" disabled={busy || !title.trim()} sx={{ whiteSpace: 'nowrap' }}>{label('create')}</Button>
            </Stack>}
            {view !== 'new' && <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 280px), 1fr))' }}>
                {projects.map(p => <Card key={p.name} variant="outlined" sx={{ minWidth: 0 }}>
                    <CardActionArea disabled={busy} onClick={() => open(p.name)}>
                        <ProjectPreview project={p} api={api} />
                        <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 1.5, py: 1 }}>
                            <ProjectIcon kind={p.kind} />
                            <Typography noWrap variant="subtitle2" title={p.name} sx={{ flex: 1 }}>{p.title || p.name}</Typography>
                            <Typography variant="caption" color="text.secondary">{label(p.kind)}</Typography>
                        </Stack>
                    </CardActionArea>
                    <Stack direction="row" sx={{ flexWrap: 'wrap', px: 0.5, pb: 0.5, '& button': { typography: 'caption' } }}>
                        {can('renameProject') && <Button disabled={busy} onClick={() => { close(); setDraft(p.title); setDialog({ action: 'rename', project: p }); }}>{label('rename')}</Button>}
                        {can('duplicateProject') && <Button disabled={busy} onClick={() => void run(() => api.duplicateProject(p.name))}>{label('duplicate')}</Button>}
                        {can('trashProject') && <Button disabled={busy} color="error" onClick={() => { close(); setDialog({ action: 'move', project: p }); }}>{label('move')}</Button>}
                    </Stack>
                </Card>)}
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

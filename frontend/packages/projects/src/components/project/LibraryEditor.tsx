import { useEffect, useRef, useState } from 'react';
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { DialogHeader } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { apiFetch } from '../../client';
import { Download } from '../icons';
import { ConfirmDialog } from '../ConfirmDialog';

interface EditorFile { path: string; name: string; updated_at?: string }

type Body =
    | { state: 'loading' }
    | { state: 'error'; message: string }
    | { state: 'ready'; text: string; updatedAt: string; truncated: boolean; binary: boolean };

const errText = async (res: Response) => ((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText;

/**
 * Edits one library file in place. Text comes from the text endpoint (UTF-8,
 * capped at 2 MiB; binary and oversized files are shown download-only). Saving
 * sends the version it read, so a file a thread wrote since is a conflict to
 * resolve (overwrite or reload) rather than silently clobbered. Closing with
 * unsaved changes asks first, and the browser asks too before leaving the page.
 * Cmd/Ctrl+S saves.
 */
export function LibraryEditor({ projectId, file, onClose, onSaved, onDownload }: {
    projectId: string;
    file: EditorFile | null;
    onClose: () => void;
    /** Called after a successful save, so the tree reloads. */
    onSaved: () => void;
    onDownload: (path: string, name: string) => void;
}) {
    const { t } = useTranslation('projects');
    // The file stays in the dialog while it fades out.
    const [shown, setShown] = useState<EditorFile | null>(file);
    if (file && file.path !== shown?.path) setShown(file);
    const [body, setBody] = useState<Body>({ state: 'loading' });
    const [text, setText] = useState('');
    const [saving, setSaving] = useState(false);
    const [conflict, setConflict] = useState(false);
    // While set, the unsaved-changes question is up and will close or reload on yes.
    const [askDiscard, setAskDiscard] = useState<null | 'close' | 'reload'>(null);
    const [loadKey, setLoadKey] = useState(0);
    const [error, setError] = useState('');
    const input = useRef<HTMLTextAreaElement>(null);

    // Load the file each time the dialog opens on another one.
    useEffect(() => {
        if (!shown) return;
        let live = true;
        setBody({ state: 'loading' });
        setConflict(false);
        setError('');
        (async () => {
            const res = await apiFetch(`/api/v1/projects/${projectId}/library/text?path=${encodeURIComponent(shown.path)}`);
            if (!res.ok) throw new Error(await errText(res));
            const data = (await res.json()) as { content?: string; updated_at?: string; truncated?: boolean; binary?: boolean };
            return { text: data.content ?? '', updatedAt: data.updated_at ?? '', truncated: !!data.truncated, binary: !!data.binary } as const;
        })().then(
            (d) => {
                if (!live) return;
                setText(d.text);
                setBody({ state: 'ready', ...d });
            },
            (e: Error) => { if (live) setBody({ state: 'error', message: e.message }); },
        );
        return () => { live = false; };
    }, [projectId, shown, loadKey]);

    const editable = body.state === 'ready' && !body.binary && !body.truncated;
    const dirty = editable && text !== body.text;

    // The browser's own guard while there are unsaved edits.
    useEffect(() => {
        if (!dirty) return;
        const before = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = ''; };
        window.addEventListener('beforeunload', before);
        return () => window.removeEventListener('beforeunload', before);
    }, [dirty]);

    const save = async (force = false) => {
        if (body.state !== 'ready' || !shown || saving) return;
        setSaving(true);
        setError('');
        try {
            const res = await apiFetch(`/api/v1/projects/${projectId}/library/file?path=${encodeURIComponent(shown.path)}`, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ content: text, ...(force ? {} : { if_unmodified: body.updatedAt }) }),
            });
            if (res.status === 409) { setConflict(true); return; }
            if (!res.ok) throw new Error(await errText(res));
            const data = (await res.json()) as { updated_at?: string };
            setBody({ ...body, text, updatedAt: data.updated_at ?? body.updatedAt });
            setConflict(false);
            onSaved();
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setSaving(false);
        }
    };

    const requestClose = () => {
        if (dirty) { setAskDiscard('close'); return; }
        onClose();
    };
    // Reload the file from disk, asking first when that would throw edits away.
    const reload = () => {
        if (dirty) { setAskDiscard('reload'); return; }
        setConflict(false);
        setLoadKey((k) => k + 1);
    };

    const onKeyDown = (e: React.KeyboardEvent) => {
        if ((e.metaKey || e.ctrlKey) && (e.key === 's' || e.key === 'S')) {
            e.preventDefault();
            void save();
        }
    };

    return (
        <>
            <Dialog open={!!file} onClose={requestClose} maxWidth="md" fullWidth aria-labelledby="library-editor-title" onKeyDown={onKeyDown}
                slotProps={{ transition: { onExited: () => { setShown(null); setBody({ state: 'loading' }); } } }}>
                <DialogHeader titleId="library-editor-title" title={<Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0 }}>
                    <Typography component="span" noWrap sx={{ fontFamily: fontMono, fontSize: fontSizes.base }}>{shown?.name ?? ''}</Typography>
                    {dirty && <Typography component="span" variant="caption" color="text.secondary">{t('library.unsaved')}</Typography>}
                </Box>} closeLabel={t('common.close')} onClose={requestClose} />
                <DialogContent sx={{ pt: 1 }}>
                    {body.state === 'loading' && <Typography variant="body2" color="text.secondary">{t('common.loading')}</Typography>}
                    {body.state === 'error' && <Alert severity="error">{body.message}</Alert>}
                    {body.state === 'ready' && (body.binary || body.truncated) && (
                        <Alert severity="info" action={<Button color="inherit" size="small" startIcon={<Download />} onClick={() => shown && onDownload(shown.path, shown.name)}>{t('library.download')}</Button>}>
                            {body.binary ? t('library.editorBinary') : t('library.editorTooLarge')}
                        </Alert>
                    )}
                    {editable && (
                        <TextField
                            value={text}
                            onChange={(e) => setText(e.target.value)}
                            multiline
                            fullWidth
                            minRows={16}
                            maxRows={28}
                            autoFocus
                            inputRef={input}
                            slotProps={{ htmlInput: { spellCheck: false, 'aria-label': t('library.editorContent') } }}
                            sx={{ '& textarea': { fontFamily: fontMono, fontSize: fontSizes.sm, lineHeight: 1.5 } }}
                        />
                    )}
                    {conflict && (
                        <Alert severity="warning" sx={{ mt: 1 }}
                            action={<Box sx={{ display: 'flex', gap: 0.5 }}>
                                <Button color="inherit" size="small" onClick={() => void save(true)}>{t('library.overwrite')}</Button>
                                <Button color="inherit" size="small" onClick={reload}>{t('library.reload')}</Button>
                            </Box>}>
                            {t('library.editorConflict')}
                        </Alert>
                    )}
                    {error && <Alert severity="error" sx={{ mt: 1 }}>{error}</Alert>}
                </DialogContent>
                <DialogActions sx={{ px: 3, pb: 2 }}>
                    <Box sx={{ flex: 1, minWidth: 0 }}>
                        {body.state === 'ready' && !body.binary && !body.truncated && (
                            <Typography variant="caption" color="text.secondary">{t('library.editorSaveHint')}</Typography>
                        )}
                    </Box>
                    <Button onClick={requestClose}>{t('common.close')}</Button>
                    <Button variant="contained" onClick={() => void save()} disabled={!editable || saving || !dirty}>{saving ? t('library.saving') : t('common.save')}</Button>
                </DialogActions>
            </Dialog>
            <ConfirmDialog
                open={askDiscard !== null}
                title={t('library.discardTitle')}
                message={t('library.discardBody', { name: shown?.name ?? '' })}
                confirmLabel={t('library.discard')}
                danger
                onConfirm={() => {
                    const what = askDiscard;
                    setAskDiscard(null);
                    if (what === 'reload') { setConflict(false); setLoadKey((k) => k + 1); } else onClose();
                }}
                onClose={() => setAskDiscard(null)}
            />
        </>
    );
}

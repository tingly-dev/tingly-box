import { useEffect, useState } from 'react';
import { textRole } from '@tingly/ui/theme/text';
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, IconButton, TextField, Typography } from '@mui/material';
import { DialogHeader } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useTranslation } from 'react-i18next';
import type { CustomCommand, CustomCommandInfo } from '../../../client';
import { Add, Close, Delete, Pencil } from '../../icons';
import { fontWeights } from '@tingly/ui/theme/text';

// Agent Skills name: lowercase letters, digits and single hyphens, 1-64 chars.
const NAME_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;
const MAX_NAME = 64;
const MAX_DESCRIPTION = 1024;
const ARGUMENTS_TOKEN = '$ARGUMENTS';

interface Form {
    name: string;
    description: string;
    prompt: string;
}

const blank: Form = { name: '', description: '', prompt: '' };

/**
 * Edits a project's own skills, the Agent Skills files it keeps at
 * .agents/skills/<name>/SKILL.md. Claude Code's .claude/skills and
 * .claude/commands and the global config.json commands are read-only here: a
 * project skill with the same name overrides them, but they are not shown. The
 * whole set is saved at once.
 */
export function CustomCommandsDialog({ open, onClose, commands, onSave, ready = true }: {
    open: boolean;
    onClose: () => void;
    /** The thread's commands; only the editable (source "skill") ones are listed. */
    commands: CustomCommandInfo[];
    onSave: (commands: CustomCommand[]) => Promise<void>;
    /** False until the thread's skills have been read; Save stays disabled. */
    ready?: boolean;
}) {
    const { t } = useTranslation('projects');
    const [draft, setDraft] = useState<CustomCommandInfo[]>([]);
    /** null shows the list; otherwise the form, with the index being edited (-1 for a new command). */
    const [editing, setEditing] = useState<{ index: number; form: Form } | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!open) return;
        setEditing(null);
        setError(null);
    }, [open]);

    // The first read may finish after the dialog opens; follow it. Edits live in
    // the form, so refreshing the list does not disturb them.
    useEffect(() => {
        if (!open) return;
        setDraft(commands.filter((c) => c.source === 'skill' && (c.scope ?? 'project') === 'project'));
    }, [open, commands]);

    const close = () => { if (!saving) onClose(); };
    const startNew = () => { setError(null); setEditing({ index: -1, form: blank }); };
    const startEdit = (index: number) => {
        const c = draft[index];
        setError(null);
        setEditing({ index, form: { name: c.name, description: c.description, prompt: c.prompt ?? '' } });
    };
    const remove = (index: number) => setDraft((prev) => prev.filter((_, i) => i !== index));

    const apply = () => {
        if (!editing) return;
        const name = editing.form.name.trim().toLowerCase();
        const description = editing.form.description.trim();
        const prompt = editing.form.prompt.trim();
        if (!NAME_RE.test(name)) {
            setError(t('project.commands.badName'));
            return;
        }
        if (!description || description.length > MAX_DESCRIPTION) {
            setError(t('project.commands.badDescription', { limit: MAX_DESCRIPTION }));
            return;
        }
        if (!prompt) {
            setError(t('project.commands.badPrompt'));
            return;
        }
        if (draft.some((c, i) => c.name === name && i !== editing.index)) {
            setError(t('project.commands.duplicate', { name }));
            return;
        }
        const next: CustomCommandInfo = { name, description, prompt, arguments: prompt.includes(ARGUMENTS_TOKEN), source: 'skill' };
        setDraft((prev) => {
            const out = [...prev];
            if (editing.index < 0) out.push(next);
            else out[editing.index] = next;
            return out.sort((a, b) => a.name.localeCompare(b.name));
        });
        setEditing(null);
        setError(null);
    };

    const save = async () => {
        setSaving(true);
        setError(null);
        try {
            await onSave(draft.map(({ name, description, prompt, arguments: hasArgs }) => ({
                name, description, prompt: prompt ?? '', arguments: hasArgs,
            })));
            onClose();
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setSaving(false);
        }
    };

    return (
        <Dialog open={open} onClose={saving ? undefined : close} maxWidth="sm" fullWidth aria-labelledby="commands-title">
            <DialogHeader
                titleId="commands-title"
                title={t(editing ? (editing.index < 0 ? 'project.commands.newTitle' : 'project.commands.editTitle') : 'project.commands.title')}
                closeLabel={t('common.close')}
                onClose={close}
                closeDisabled={saving}
            />
            <DialogContent sx={{ pt: 0.5 }}>
                {editing ? (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                        <TextField
                            label={t('project.commands.name')}
                            value={editing.form.name}
                            onChange={(e) => setEditing({ ...editing, form: { ...editing.form, name: e.target.value } })}
                            helperText={t('project.commands.nameHelp')}
                            size="small"
                            fullWidth
                            autoFocus
                            slotProps={{ input: { sx: { fontFamily: fontMono } }, htmlInput: { maxLength: MAX_NAME } }}
                        />
                        <TextField
                            label={t('project.commands.description')}
                            value={editing.form.description}
                            onChange={(e) => setEditing({ ...editing, form: { ...editing.form, description: e.target.value } })}
                            helperText={t('project.commands.descriptionHelp', { limit: MAX_DESCRIPTION })}
                            size="small"
                            fullWidth
                            slotProps={{ htmlInput: { maxLength: MAX_DESCRIPTION } }}
                        />
                        <TextField
                            label={t('project.commands.prompt')}
                            value={editing.form.prompt}
                            onChange={(e) => setEditing({ ...editing, form: { ...editing.form, prompt: e.target.value } })}
                            helperText={t('project.commands.promptHelp')}
                            multiline
                            minRows={6}
                            maxRows={14}
                            size="small"
                            fullWidth
                            slotProps={{ input: { sx: { ...textRole.monoSmall } } }}
                        />
                    </Box>
                ) : (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
                        <Typography variant="caption" color="text.secondary">{t('project.commands.help')}</Typography>
                        {draft.length === 0 && (
                            <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>{t('project.commands.empty')}</Typography>
                        )}
                        {draft.map((c, i) => (
                            <Box key={c.name} sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1, py: 0.75, border: 1, borderColor: 'divider', borderRadius: radius.row }}>
                                <Box sx={{ minWidth: 0, flex: 1 }}>
                                    <Box component="span" sx={{ fontFamily: fontMono, fontWeight: fontWeights.semibold, fontSize: fontSizes.base }}>/{c.name}</Box>
                                    <Typography variant="caption" color="text.secondary" noWrap component="div">{c.description}</Typography>
                                </Box>
                                <IconButton size="small" aria-label={t('common.edit')} onClick={() => startEdit(i)}><Pencil fontSize="small" /></IconButton>
                                <IconButton size="small" aria-label={t('common.delete')} onClick={() => remove(i)}><Delete fontSize="small" /></IconButton>
                            </Box>
                        ))}
                        <Box>
                            <Button size="small" startIcon={<Add />} onClick={startNew}>{t('project.commands.add')}</Button>
                        </Box>
                    </Box>
                )}
                {error && <Alert severity="error" sx={{ mt: 2 }} onClose={() => setError(null)}>{error}</Alert>}
            </DialogContent>
            <DialogActions>
                {editing ? (
                    <>
                        <Button color="inherit" startIcon={<Close />} onClick={() => { setEditing(null); setError(null); }}>{t('common.cancel')}</Button>
                        <Button variant="contained" onClick={apply}>{editing.index < 0 ? t('project.commands.add') : t('common.save')}</Button>
                    </>
                ) : (
                    <>
                        <Button color="inherit" onClick={close} disabled={saving}>{t('common.cancel')}</Button>
                        <Button variant="contained" onClick={() => void save()} disabled={saving || !ready}>{t('common.save')}</Button>
                    </>
                )}
            </DialogActions>
        </Dialog>
    );
}

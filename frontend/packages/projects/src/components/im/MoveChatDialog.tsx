import { useMemo, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, InputAdornment, TextField, Typography } from '@mui/material';
import { DialogHeader, EmptyState } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { useTranslation } from 'react-i18next';
import type { ChannelBinding } from '../../client/channelBindings';
import { isFolder, type ProjectSummary } from '../../client';
import type { ImChat } from '../../host/ProjectsHost';
import { Folder, Info, Search, Stack, Star } from '../icons';
import { ChoiceList, type Choice } from './ChoiceList';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { textRole } from '@tingly/ui/theme/text';

/** From this many places on, the dialog offers a search and scrolls its list. */
export const SEARCH_FROM = 7;

/** Starred projects, other projects, paused projects, then folders; each group keeps its order. */
const rank = (p: ProjectSummary) => (isFolder(p) ? 3 : p.paused ? 2 : p.starred ? 0 : 1);

interface Props {
    /** The chat to bind or move; null closes the dialog. */
    chat: ImChat | null;
    /** Where it is bound now. */
    bound?: ChannelBinding;
    /** The projects a chat can be bound to (folders are bound by thread, from their page). */
    projects: ProjectSummary[];
    onClose: () => void;
    /** Resolves when done; rejects (after reporting) to keep the dialog open. */
    onMove: (chat: ImChat, projectId: string) => Promise<void>;
    /** Removes the chat's binding (offered while it is bound); same contract as onMove. */
    onUnbind?: (chat: ImChat, binding: ChannelBinding) => Promise<void>;
}

/** Bind, move or unbind one chat (the chat side of "bind from either side"). */
export function MoveChatDialog({ chat, bound, projects, onClose, onMove, onUnbind }: Props) {
    const { t } = useTranslation('projects');
    const [picked, setPicked] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const [q, setQ] = useState('');

    const close = () => {
        setPicked(null);
        setQ('');
        onClose();
    };

    // Moving to where it already is changes nothing, so that project is not offered.
    const places = useMemo(
        () => projects.filter((p) => p.id !== bound?.project_id || (isFolder(p) && !!bound.target_thread_id)).sort((a, b) => rank(a) - rank(b)),
        [projects, bound],
    );
    const searchable = places.length >= SEARCH_FROM;
    const needle = q.trim().toLowerCase();
    // A folder is found by its path too: two folders can share a name.
    const shown = needle ? places.filter((p) => p.name.toLowerCase().includes(needle) || (p.path ?? '').toLowerCase().includes(needle)) : places;
    const items: Choice[] = shown.map((p) => ({
        key: p.id,
        lead: isFolder(p)
            ? <Folder sx={{ fontSize: iconSize.lg, color: 'text.secondary' }} />
            : p.starred ? <Star sx={{ fontSize: iconSize.lg, color: 'text.secondary' }} /> : <Stack sx={{ fontSize: iconSize.lg, color: 'text.secondary' }} />,
        title: p.name,
        subtitle: isFolder(p) ? p.path || t('im.focus.folder') : t('im.focus.project'),
    }));

    const submit = async () => {
        if (!chat || !picked) return;
        setBusy(true);
        try {
            await onMove(chat, picked);
            close();
        } catch {
            // reported by the caller; stay open
        } finally {
            setBusy(false);
        }
    };

    const unbind = async () => {
        if (!chat || !bound || !onUnbind) return;
        setBusy(true);
        try {
            await onUnbind(chat, bound);
            close();
        } catch {
            // reported by the caller; stay open
        } finally {
            setBusy(false);
        }
    };

    const title = t('im.settings.pickProject', { chat: chat?.title ?? '' });
    return (
        <Dialog open={!!chat} onClose={busy ? undefined : close} maxWidth="sm" fullWidth aria-labelledby="move-chat-title">
            <DialogHeader titleId="move-chat-title" title={title} closeLabel={t('common.close')} onClose={close} closeDisabled={busy} />
            <DialogContent sx={{ pt: 0.5, display: 'flex', flexDirection: 'column', minHeight: 0 }}>
                {searchable && (
                    <TextField
                        size="small" fullWidth autoFocus value={q} onChange={(e) => setQ(e.target.value)}
                        placeholder={t('im.settings.searchProjects')}
                        slotProps={{ htmlInput: { 'aria-label': t('im.settings.searchProjects') }, input: { startAdornment: <InputAdornment position="start"><Search fontSize="small" /></InputAdornment> } }}
                        sx={{ mb: 1.5, flexShrink: 0 }}
                    />
                )}
                {/* A long list scrolls on its own: the search, the note and the
                    buttons stay in view. */}
                <Box sx={{ overflowY: 'auto', minHeight: 0, maxHeight: searchable ? 'min(420px, 50vh)' : undefined, mx: -0.5, px: 0.5, py: 0.25 }}>
                    {places.length === 0 ? (
                        <EmptyState compact title={t('im.settings.noProjects')} />
                    ) : items.length === 0 ? (
                        <Typography color="text.secondary" sx={{ py: 2, textAlign: 'center', fontSize: fontSizes.base }}>{t('im.settings.noMatch')}</Typography>
                    ) : (
                        <ChoiceList items={items} value={picked} onChange={setPicked} label={title} />
                    )}
                </Box>
                <Box sx={{ display: 'flex', gap: 1, alignItems: 'flex-start', mt: 2, color: 'text.secondary', flexShrink: 0 }}>
                    <Info sx={{ fontSize: iconSize.sm, mt: 0.25, flexShrink: 0 }} />
                    <Typography sx={{ ...textRole.caption }}>{t('im.bind.note')}</Typography>
                </Box>
            </DialogContent>
            <DialogActions>
                {/* Not bound anywhere is a choice too: the chat stops reaching any project. */}
                {bound && onUnbind && (
                    <Button color="error" onClick={() => void unbind()} disabled={busy} sx={{ mr: 'auto' }}>{t('im.settings.unbindAction')}</Button>
                )}
                <Button onClick={close} color="inherit" disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" onClick={() => void submit()} disabled={!picked || busy}>{t('im.bind.submit')}</Button>
            </DialogActions>
        </Dialog>
    );
}

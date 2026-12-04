import { useState } from 'react';
import { CircularProgress, IconButton, Tooltip, Typography } from '@mui/material';
import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { ThreadEvent } from '../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { ListRow } from '../ListRow';
import { ArrowUpward, Close, Pencil } from '../icons';

/** The messages of a thread the user chose to send after the running turn, still held. */
export function heldMessages(events: ThreadEvent[] | null | undefined): ThreadEvent[] {
    return (events ?? []).flatMap((e) => {
        if (e.kind !== 'queued') return [];
        try {
            return (JSON.parse(e.payload ?? '{}') as { state?: string }).state === 'held' ? [e] : [];
        } catch {
            return [];
        }
    });
}

interface Props {
    held: ThreadEvent[];
    /** The running turn can take a message now: each chip offers Insert now. */
    canInsert?: boolean;
    /** Adds a held message to the running turn now; rejects with the reason to show. */
    onInsert?: (e: ThreadEvent) => Promise<void>;
    /** Takes a message back into the message box to edit. */
    onEdit?: (e: ThreadEvent) => void;
    onRemove?: (e: ThreadEvent) => void;
}

/**
 * Sits right above the message box: what will be sent when this turn ends,
 * each with Edit (back into the box) and Remove. Neutral: a held message is
 * nothing the user has to act on. While the running turn can take a message,
 * a chip also offers Insert now, which sends it into that turn instead of
 * waiting for the next one; a failure (the turn cannot take it, or already
 * ended) stays visible on the chip, which can be tried again.
 */
export function HeldMessages({ held, canInsert = false, onInsert, onEdit, onRemove }: Props) {
    const { t } = useTranslation('projects');
    const [pending, setPending] = useState<string | null>(null);
    const [failed, setFailed] = useState<{ id: string; message: string } | null>(null);
    if (held.length === 0) return null;

    const insert = async (e: ThreadEvent) => {
        if (!onInsert || pending) return;
        setPending(e.id);
        setFailed(null);
        try {
            await onInsert(e);
        } catch (err) {
            setFailed({ id: e.id, message: (err as Error)?.message || t('queue.insertFailed') });
        } finally {
            setPending(null);
        }
    };

    return (
        <Box role="list" aria-label={t('queue.heading')} sx={{ mb: 1, display: 'flex', flexDirection: 'column', gap: 0.5 }}>
            <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', px: 0.5 }}>{t('queue.heading')}</Typography>
            {held.map((h) => (
                <Box key={h.id} data-testid={`held-${h.id}`}>
                    <ListRow
                        outlined
                        role="listitem"
                        title={<span title={h.content}>{h.content || t('queue.attachmentsOnly')}</span>}
                        end={(
                            <Box sx={{ display: 'flex', flexShrink: 0 }}>
                                {canInsert && onInsert && (
                                    <Tooltip title={t('queue.insertNowHint')}>
                                        {/* A disabled child needs a span for the tooltip to still show. */}
                                        <span>
                                            <IconButton size="small" color="primary" onClick={() => void insert(h)} disabled={pending !== null} aria-label={t('queue.insertNow')}>
                                                {pending === h.id ? <CircularProgress size={16} color="inherit" /> : <ArrowUpward sx={{ fontSize: 16 }} />}
                                            </IconButton>
                                        </span>
                                    </Tooltip>
                                )}
                                {onEdit && (
                                    <Tooltip title={t('queue.edit')}>
                                        <IconButton size="small" onClick={() => onEdit(h)} aria-label={t('queue.edit')}><Pencil sx={{ fontSize: 16 }} /></IconButton>
                                    </Tooltip>
                                )}
                                {onRemove && (
                                    <Tooltip title={t('queue.remove')}>
                                        <IconButton size="small" onClick={() => onRemove(h)} aria-label={t('queue.remove')}><Close sx={{ fontSize: 16 }} /></IconButton>
                                    </Tooltip>
                                )}
                            </Box>
                        )}
                    />
                    {failed?.id === h.id && (
                        <Typography variant="caption" color="error" role="alert" sx={{ display: 'block', px: 0.5, mt: 0.25 }}>{failed.message}</Typography>
                    )}
                </Box>
            ))}
        </Box>
    );
}

import { useState } from 'react';
import { CircularProgress, IconButton, Tooltip, Typography } from '@mui/material';
import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { ThreadEvent } from '../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { ListRow } from '../ListRow';
import { ConfirmDialog } from '../ConfirmDialog';
import { ArrowUpward, Close, Pencil, Stop } from '../icons';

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

type Action = 'insert' | 'interrupt';

interface Props {
    held: ThreadEvent[];
    /** The running turn can take a message now: each chip offers Join this turn. */
    canInsert?: boolean;
    /** A turn is running: each chip offers Interrupt and respond. */
    canInterrupt?: boolean;
    /** Adds a held message to the running turn (read at the model's next step, without interrupting it); rejects with the reason to show. */
    onInsert?: (e: ThreadEvent) => Promise<void>;
    /** Stops the running turn and answers this message in a new turn right away; rejects with the reason to show. */
    onInterrupt?: (e: ThreadEvent) => Promise<void>;
    /** Takes a message back into the message box to edit. */
    onEdit?: (e: ThreadEvent) => void;
    onRemove?: (e: ThreadEvent) => void;
}

/**
 * Sits right above the message box: what will be sent when this turn ends,
 * each with Edit (back into the box) and Remove. Neutral: a held message is
 * nothing the user has to act on. While a turn runs, a chip offers two
 * different things:
 *
 * - Join this turn (a primary arrow): the message joins the turn as it is,
 *   and Claude reads it at its next step; the current request is not
 *   interrupted.
 * - Interrupt and respond (a red stop): the turn is stopped the way the Stop
 *   button means it (what it already produced stays) and the message is
 *   answered in a new turn right away. It asks once before doing that.
 *
 * A failure stays visible on the chip, which can be tried again.
 */
export function HeldMessages({ held, canInsert = false, canInterrupt = false, onInsert, onInterrupt, onEdit, onRemove }: Props) {
    const { t } = useTranslation('projects');
    const [pending, setPending] = useState<{ id: string; action: Action } | null>(null);
    const [failed, setFailed] = useState<{ id: string; message: string } | null>(null);
    const [confirming, setConfirming] = useState<ThreadEvent | null>(null);
    if (held.length === 0) return null;

    const run = async (action: Action, e: ThreadEvent) => {
        const handler = action === 'insert' ? onInsert : onInterrupt;
        if (!handler || pending) return;
        setPending({ id: e.id, action });
        setFailed(null);
        try {
            await handler(e);
        } catch (err) {
            const fallback = action === 'insert' ? t('queue.insertFailed') : t('queue.interruptFailed');
            setFailed({ id: e.id, message: (err as Error)?.message || fallback });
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
                                            <IconButton size="small" color="primary" onClick={() => void run('insert', h)} disabled={pending !== null} aria-label={t('queue.insertNow')}>
                                                {pending?.id === h.id && pending.action === 'insert' ? <CircularProgress size={16} color="inherit" /> : <ArrowUpward sx={{ fontSize: 16 }} />}
                                            </IconButton>
                                        </span>
                                    </Tooltip>
                                )}
                                {canInterrupt && onInterrupt && (
                                    <Tooltip title={t('queue.interruptNowHint')}>
                                        <span>
                                            <IconButton size="small" color="error" onClick={() => setConfirming(h)} disabled={pending !== null} aria-label={t('queue.interruptNow')}>
                                                {pending?.id === h.id && pending.action === 'interrupt' ? <CircularProgress size={16} color="inherit" /> : <Stop sx={{ fontSize: 16 }} />}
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
            <ConfirmDialog
                open={confirming !== null}
                danger
                title={t('queue.interruptTitle')}
                message={t('queue.interruptBody')}
                confirmLabel={t('queue.interruptConfirm')}
                onConfirm={() => { const e = confirming; setConfirming(null); if (e) void run('interrupt', e); }}
                onClose={() => setConfirming(null)}
            />
        </Box>
    );
}

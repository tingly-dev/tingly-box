import { useState } from 'react';
import { Button, CircularProgress, IconButton, Tooltip, Typography } from '@mui/material';
import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { ThreadEvent } from '../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { ListRow } from '../ListRow';
import { ArrowUpward, Close, Pencil, Stop } from '../icons';
import { ENABLE_INTERRUPT_SEND } from '../../features';

/** A chip event's payload: its state, and whether it is a /compact (which runs only as its own turn). */
function chipPayload(e: ThreadEvent): { state?: string; compact?: boolean } {
    try {
        return JSON.parse(e.payload ?? '{}') as { state?: string; compact?: boolean };
    } catch {
        return {};
    }
}

/** The messages of a thread the user chose to send after the running turn, still held. */
export function heldMessages(events: ThreadEvent[] | null | undefined): ThreadEvent[] {
    return (events ?? []).filter((e) => e.kind === 'queued' && chipPayload(e).state === 'held');
}

type Action = 'insert' | 'interrupt';

interface Props {
    held: ThreadEvent[];
    /** The running turn can take a message now: each chip offers Insert into this turn. */
    canInsert?: boolean;
    /** A turn is running: each chip offers Stop the current turn and send in a new turn. */
    canInterrupt?: boolean;
    /** Writes the message into the running turn (read at the model's next step; it cannot be withdrawn); rejects with the reason to show. */
    onInsert?: (e: ThreadEvent) => Promise<void>;
    /** Stops the running turn and answers this message in a new turn right away; rejects with the reason to show. */
    onInterrupt?: (e: ThreadEvent) => Promise<void>;
    /** Takes a message back into the message box to edit. */
    onEdit?: (e: ThreadEvent) => void;
    onRemove?: (e: ThreadEvent) => void;
    /** Takes every waiting message back (Stop leaves them waiting); their text goes back into the box. */
    onClear?: () => Promise<void>;
}

/**
 * Sits right above the message box: what waits for after this turn (Waiting),
 * each with Edit (back into the box) and Remove. A held message is nothing the
 * user has to act on. While a turn runs, a chip offers two different actions,
 * both a single click:
 *
 * - Insert into this turn (a primary arrow): the message is written into the
 *   running turn now and Claude reads it at its next step. It does not
 *   interrupt, and it cannot be withdrawn once written.
 * - Stop the current turn and send in a new turn (a red stop): the turn is
 *   stopped the way the Stop button means it (what it already produced stays)
 *   and the message is answered in a new turn right away.
 *
 * Stopping the turn leaves them waiting: they run after it. Clear, in the
 * heading, takes them all back into the box instead.
 *
 * A failure stays visible on the chip, which can be tried again.
 */
export function HeldMessages({ held, canInsert = false, canInterrupt = false, onInsert, onInterrupt, onEdit, onRemove, onClear }: Props) {
    const { t } = useTranslation('projects');
    const [pending, setPending] = useState<{ id: string; action: Action } | null>(null);
    const [failed, setFailed] = useState<{ id: string; message: string } | null>(null);
    const [clearing, setClearing] = useState(false);
    if (held.length === 0) return null;

    const clear = async () => {
        if (!onClear || clearing) return;
        setClearing(true);
        try {
            await onClear();
        } finally {
            setClearing(false);
        }
    };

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
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 0.5 }}>
                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', flex: 1 }}>{t('queue.heading')}</Typography>
                {onClear && (
                    <Tooltip title={t('queue.clearHint')}>
                        <span>
                            <Button size="small" color="inherit" onClick={() => void clear()} disabled={clearing || pending !== null} sx={{ color: 'text.secondary', minWidth: 0, py: 0, fontSize: fontSizes.sm }}>{t('queue.clear')}</Button>
                        </span>
                    </Tooltip>
                )}
            </Box>
            {held.map((h) => (
                <Box key={h.id} data-testid={`held-${h.id}`}>
                    <ListRow
                        outlined
                        role="listitem"
                        title={<span title={h.content}>{h.content || t('queue.attachmentsOnly')}</span>}
                        end={(
                            <Box sx={{ display: 'flex', flexShrink: 0 }}>
                                {canInsert && !chipPayload(h).compact && onInsert && (
                                    <Tooltip title={t('queue.insertNowHint')}>
                                        {/* A disabled child needs a span for the tooltip to still show. */}
                                        <span>
                                            <IconButton size="small" color="primary" onClick={() => void run('insert', h)} disabled={pending !== null} aria-label={t('queue.insertNow')}>
                                                {pending?.id === h.id && pending.action === 'insert' ? <CircularProgress size={16} color="inherit" /> : <ArrowUpward sx={{ fontSize: 16 }} />}
                                            </IconButton>
                                        </span>
                                    </Tooltip>
                                )}
                                {ENABLE_INTERRUPT_SEND && canInterrupt && onInterrupt && (
                                    <Tooltip title={t('queue.interruptNowHint')}>
                                        <span>
                                            <IconButton size="small" color="error" onClick={() => void run('interrupt', h)} disabled={pending !== null} aria-label={t('queue.interruptNow')}>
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
        </Box>
    );
}

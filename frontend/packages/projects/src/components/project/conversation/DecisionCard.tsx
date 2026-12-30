import { useState, type ReactNode } from 'react';
import { Box, Button, IconButton, Menu, MenuItem, Paper, TextField, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Thread } from '../../../client';
import { ArrowForward, Check, ExpandMore, MoreHoriz } from '../../icons';
import { decisionAutoAt, decisionClosedText, decisionSource, parsePayload, type DecisionAuto, type DecisionMessage, type DecisionPayload, type DismissReason } from './decision';
import { CardHeader } from '../../../transcript';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatFocusRing, chatOpacity } from '../../../transcript/chatTokens';

/**
 * The thread and PR or issue a card is about, with the thread a link to open
 * it. A card the coordinator asked about the project itself says so, so the
 * absence of a thread is never ambiguous.
 */
function DecisionSource({ d, threads, here, onOpen }: { d: DecisionPayload; threads: Map<string, Thread>; here?: string; onOpen: (id: string) => void }) {
    const { t } = useTranslation('projects');
    const { thread: title, item } = decisionSource(d, threads, t);
    return (
        <Typography variant="caption" color="text.secondary" sx={{ display: 'flex', alignItems: 'baseline', gap: 0.5, minWidth: 0, mb: 0.5, px: 0.25 }}>
            <span>{t('conversation.decisionAbout')}</span>
            {/* Inside the thread it is about, the thread is "this thread", not a link back to where the user already is. */}
            {d.thread_id && d.thread_id === here && <Box component="span" sx={{ flexShrink: 0, fontWeight: fontWeights.semibold, color: 'text.primary' }}>{t('conversation.decisionHere')}</Box>}
            {title && d.thread_id && d.thread_id !== here && (
                <Box component="button" type="button" onClick={() => onOpen(d.thread_id!)} title={t('conversation.openThread')}
                    sx={{ minWidth: 0, p: 0, border: 0, bgcolor: 'transparent', font: 'inherit', fontWeight: fontWeights.semibold, color: 'text.primary', cursor: 'pointer', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', '&:hover': { textDecoration: 'underline' } }}>
                    {title}
                </Box>
            )}
            {(title || (d.thread_id && d.thread_id === here)) && item && <span>·</span>}
            {item && <Box component="span" sx={{ flexShrink: 0 }}>{item}</Box>}
            {!title && !item && !(d.thread_id && d.thread_id === here) && <span>{t('conversation.decisionWholeProject')}</span>}
        </Typography>
    );
}

/** A card's quiet link back to where it lives (the conversation, a thread): a link, not the card, so acting on the card never jumps. */
export function ShowLink({ onClick, children }: { onClick: () => void; children: ReactNode }) {
    return (
        <Button size="small" color="inherit" endIcon={<ArrowForward sx={{ fontSize: iconSize.xs }} />} onClick={onClick}
            sx={{ flexShrink: 0, p: 0.25, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
            {children}
        </Button>
    );
}

/**
 * A question the coordinator needs answered: a choice that changes the goal
 * or a step that cannot be undone. The recommended option leads; an answered
 * card keeps the pick and drops the buttons.
 *
 * The conversation renders this card in place. The coordinator status bar
 * renders the same card in its expansion, so a waiting decision can be
 * answered without jumping; there onShow adds a link back to the entry in the
 * conversation. Both places call the same choose handler.
 *
 * A card that closed unanswered (its PR settled, a newer card replaced it, it
 * expired, the coordinator withdrew it or the user dismissed it) stays as a
 * card with its question and the reason; its options, never picked, fold
 * behind "Options (N)" and open dimmed. A card still
 * waiting can be closed by the user from its menu: handled (answered in the
 * chat or done elsewhere) or dismissed.
 */
export function DecisionCard({ message, threads, here, auto, onChoose, onDismiss, onOpen, onShow, disabled }: {
    message: DecisionMessage;
    threads: Map<string, Thread>;
    /** The thread whose view renders the card (a card about it shows there too): its name is plain text. */
    here?: string;
    /** The coordinator's auto-answer setting: the header says whether and when an open card answers itself. */
    auto?: DecisionAuto;
    onChoose: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Closes the card without an answer; no menu when unset. */
    onDismiss?: (messageId: string, reason: DismissReason) => Promise<void>;
    onOpen: (id: string) => void;
    /** When set, a link back to the card's place in the conversation. */
    onShow?: (id: string) => void;
    disabled: boolean;
}) {
    const { t, i18n } = useTranslation('projects');
    const [busy, setBusy] = useState(false);
    const [typing, setTyping] = useState(false);
    const [text, setText] = useState('');
    const [menu, setMenu] = useState<HTMLElement | null>(null);
    // A closed card keeps its frame and question but folds its options: they were never picked.
    const [showOptions, setShowOptions] = useState(false);
    const d = parsePayload<DecisionPayload>(message.payload);
    if (!d) return null;
    const closed = decisionClosedText(d, t);
    // A closed card reads like an answered one: no buttons, the options dimmed.
    const answered = (d.chosen !== undefined && d.chosen !== null) || !!d.custom || !!closed;
    const autoAt = auto && !answered ? decisionAutoAt(message.created_at ?? message.timestamp, auto) : null;
    const dismiss = async (reason: DismissReason) => {
        setMenu(null);
        if (!onDismiss || !message.id) return;
        setBusy(true);
        try {
            await onDismiss(message.id, reason);
        } finally {
            setBusy(false);
        }
    };
    const choose = async (index: number, custom?: string) => {
        setBusy(true);
        try {
            if (custom === undefined) await onChoose(message.id!, index);
            else await onChoose(message.id!, index, custom);
        } finally {
            setBusy(false);
        }
    };
    const words = text.trim();
    const sendCustom = () => { if (words && !busy && !disabled) void choose(-1, words); };
    return (
        <Box sx={{ minWidth: 0 }}>
        {/* What the card is about leads it from outside, the way an author line leads a message. */}
        <DecisionSource d={d} threads={threads} here={here} onOpen={onOpen} />
        <Paper variant="outlined" data-testid="decision-card" data-event-id={message.id}
            sx={{ borderRadius: radius.card, p: 1.5, transition: transition(['border-color', 'box-shadow'], 'highlight'), '&[data-focused]': { borderColor: 'primary.main', boxShadow: (th) => `0 0 0 ${chatFocusRing.card}px ${th.palette.primary.main}` } }}>
            <CardHeader who={t('conversation.decisionWho')} kind={t('conversation.decisionKind')} at={message.created_at ?? message.timestamp}
                auto={auto && !answered ? (autoAt ? t('conversation.decisionAutoAt', { time: autoAt.toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' }) }) : t('conversation.decisionAutoNever')) : undefined}
                autoTitle={t('conversation.decisionAutoBy')}>
                {onDismiss && !answered && message.id && (
                    <>
                        <IconButton size="small" aria-label={t('conversation.decisionCloseMenu')} title={t('conversation.decisionCloseMenu')}
                            disabled={busy} onClick={(e) => setMenu(e.currentTarget)} sx={{ p: iconButtonPadding.inline, color: 'text.secondary' }}>
                            <MoreHoriz sx={{ fontSize: iconSize.sm }} />
                        </IconButton>
                        <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
                            <MenuItem onClick={() => void dismiss('handled')}>{t('conversation.decisionMarkHandled')}</MenuItem>
                            <MenuItem onClick={() => void dismiss('dismissed')}>{t('conversation.decisionDismiss')}</MenuItem>
                        </Menu>
                    </>
                )}
                {onShow && message.id && <ShowLink onClick={() => onShow(message.id!)}>{t('conversation.showInConversation')}</ShowLink>}
            </CardHeader>
            <Typography sx={{ fontWeight: fontWeights.semibold, fontSize: fontSizes.base, color: 'text.primary' }}>{d.question}</Typography>
            {d.context && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25, whiteSpace: 'pre-wrap' }}>{d.context}</Typography>}
            {closed && (
                <Box data-testid="decision-closed" sx={{ display: 'flex', alignItems: 'center', gap: 0.75, mt: 0.75, minWidth: 0 }}>
                    <Tag look="outline" label={t('conversation.decisionClosedLabel')} sx={{ flexShrink: 0 }} />
                    <Typography variant="body2" color="text.secondary" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }} title={closed}>{closed}</Typography>
                    {d.options.length > 0 && (
                        <Button size="small" color="inherit" aria-expanded={showOptions} onClick={() => setShowOptions((v) => !v)}
                            endIcon={<ExpandMore sx={{ fontSize: '16px !important', transform: showOptions ? 'rotate(180deg)' : 'none', transition: transition('transform', 'base') }} />}
                            sx={{ flexShrink: 0, ml: 'auto', p: 0.25, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                            {t('conversation.decisionOptions', { count: d.options.length })}
                        </Button>
                    )}
                </Box>
            )}
            {(!closed || showOptions) && <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, mt: 1 }}>
                {d.options.map((o, i) => {
                    const picked = answered && d.chosen === i;
                    const recommended = !answered && d.recommended === i;
                    return (
                        <Box key={i} data-testid={`decision-option-${i}`} sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', opacity: answered && !picked ? chatOpacity.spent : 1 }}>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <Typography sx={{ fontWeight: fontWeights.semibold, fontSize: fontSizes.base, color: 'text.primary' }}>
                                    {o.label}
                                    {recommended && <Tag label={t('conversation.recommended')} size="sm" sx={{ ml: 1 }} />}
                                </Typography>
                                {o.consequence && <Typography variant="body2" color="text.secondary">{o.consequence}</Typography>}
                                {recommended && d.reason && <Typography variant="caption" color="text.secondary">{d.reason}</Typography>}
                            </Box>
                            {picked ? (
                                d.auto
                                    ? <Tag label={t('conversation.autoAnswered')} aria-label={t('conversation.autoAnswered')} size="sm" />
                                    : <Check fontSize="small" color="primary" aria-label={t('conversation.chosen')} />
                            ) : !answered && (
                                <Button size="small" variant={recommended ? 'contained' : 'outlined'} disabled={busy || disabled} onClick={() => void choose(i)}>{t('conversation.choose')}</Button>
                            )}
                        </Box>
                    );
                })}
                {d.custom && (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover' }}>
                        <Box sx={{ flex: 1, minWidth: 0 }}>
                            <Typography variant="caption" color="text.secondary">{t('conversation.customAnswer')}</Typography>
                            <Typography sx={{ fontWeight: fontWeights.semibold, fontSize: fontSizes.base, color: 'text.primary', whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{d.custom}</Typography>
                        </Box>
                        <Check fontSize="small" color="primary" aria-label={t('conversation.chosen')} />
                    </Box>
                )}
                {!answered && !typing && (
                    <Button size="small" variant="outlined" color="inherit" disabled={busy || disabled} onClick={() => setTyping(true)} sx={{ alignSelf: 'flex-start' }}>
                        {t('conversation.customOption')}
                    </Button>
                )}
                {!answered && typing && (
                    <Box component="form" onSubmit={(e: React.FormEvent) => { e.preventDefault(); sendCustom(); }} sx={{ display: 'flex', flexDirection: 'column', gap: 0.75 }}>
                        <TextField
                            autoFocus multiline maxRows={6} size="small" fullWidth
                            value={text} disabled={busy || disabled}
                            onChange={(e) => setText(e.target.value)}
                            onKeyDown={(e) => {
                                if (e.key === 'Escape') { setTyping(false); setText(''); }
                                else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) { e.preventDefault(); sendCustom(); }
                            }}
                            placeholder={t('conversation.customPlaceholder')}
                            slotProps={{ htmlInput: { 'aria-label': t('conversation.customPlaceholder'), maxLength: 2000 } }}
                        />
                        <Box sx={{ display: 'flex', gap: 1 }}>
                            <Button type="submit" size="small" variant="contained" disabled={!words || busy || disabled}>{t('conversation.customSend')}</Button>
                            <Button size="small" color="inherit" disabled={busy} onClick={() => { setTyping(false); setText(''); }}>{t('conversation.customCancel')}</Button>
                        </Box>
                    </Box>
                )}
            </Box>}
        </Paper>
        </Box>
    );
}

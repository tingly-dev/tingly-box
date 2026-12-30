import { motion } from '@tingly/ui/theme/motion';
import {Box, Fade, Paper, Popper, Typography} from '@mui/material';
import { textRole } from '@tingly/ui/theme/text';
import type {SxProps, Theme} from '@mui/material/styles';
import {fontSizes} from '@tingly/ui/theme/fonts';
import {radius} from '@tingly/ui/theme/radius';
import type {FocusEvent, KeyboardEvent, PointerEvent, ReactNode} from 'react';
import {useCallback, useEffect, useRef, useState} from 'react';
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { chatPreview } from './chatTokens';

// How long the pointer rests on a row before its preview shows, and how long
// the preview lingers after the pointer leaves (time to cross the gap into it).
export const PREVIEW_OPEN_DELAY = 400;
export const PREVIEW_CLOSE_DELAY = 150;

// A preview shows at most this much of one text; the rest is a click away.
const MAX_CHARS = 3000;
const MAX_LINES = 60;

// clip keeps a preview's text short: the first MAX_LINES lines and MAX_CHARS
// characters, and whether anything was cut.
export const clip = (text: string, maxChars = MAX_CHARS, maxLines = MAX_LINES): {text: string; clipped: boolean} => {
    let out = text.length > maxChars ? text.slice(0, maxChars) : text;
    const lines = out.split('\n');
    if (lines.length > maxLines) out = lines.slice(0, maxLines).join('\n');
    return out.length < text.length ? {text: out.trimEnd() + '\n…', clipped: true} : {text, clipped: false};
};

const canHover = () => typeof window === 'undefined' || !window.matchMedia || !window.matchMedia('(hover: none)').matches;

// HoverPreview shows what a folded row holds while the pointer rests on it,
// or while it has keyboard focus, without opening it: a capped, scrolling
// card beside the row that stays open while the pointer is on it (to scroll
// and select). A click still opens the row in place and dismisses the
// preview; touch screens keep click only. `render` runs only while the
// preview shows; null means nothing to preview.
export const HoverPreview = ({render, disabled = false, children, sx, ...rest}: {
    render: () => ReactNode;
    disabled?: boolean;
    children: ReactNode;
    sx?: SxProps<Theme>;
    'data-call-ids'?: string;
}) => {
    const [open, setOpen] = useState(false);
    const anchor = useRef<HTMLDivElement>(null);
    const card = useRef<HTMLDivElement>(null);
    const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
    // Set by a pointer press (or a click) until the pointer leaves or focus
    // goes: the focus a click gives is not a keyboard focus, and a row just
    // clicked should not preview again under the pointer.
    const pressed = useRef(false);


    const clear = () => {
        if (timer.current) clearTimeout(timer.current);
        timer.current = undefined;
    };
    const later = (next: boolean, ms: number) => {
        clear();
        timer.current = setTimeout(() => setOpen(next), ms);
    };
    const close = useCallback(() => {
        clear();
        setOpen(false);
    }, []);
    useEffect(() => clear, []);
    useEffect(() => {
        if (disabled) close();
    }, [disabled, close]);

    const inCard = (target: EventTarget | null) => !!target && !!card.current?.contains(target as Node);

    const onPointerEnter = (e: PointerEvent) => {
        if (e.pointerType === 'touch' || disabled || pressed.current || !canHover()) return;
        if (open) clear();
        else later(true, PREVIEW_OPEN_DELAY);
    };
    const onPointerLeave = (e: PointerEvent) => {
        if (e.pointerType === 'touch') return;
        pressed.current = false;
        // Dragging a selection out of the card should not close it under the drag.
        if (open && e.buttons !== 0) return;
        if (open) later(false, PREVIEW_CLOSE_DELAY);
        else clear();
    };
    const onPointerDown = (e: PointerEvent) => {
        if (inCard(e.target)) return;
        pressed.current = true;
        close();
    };
    const onFocus = (e: FocusEvent) => {
        if (inCard(e.target) || disabled || pressed.current || !canHover()) return;
        later(true, PREVIEW_OPEN_DELAY);
    };
    const onBlur = (e: FocusEvent) => {
        if (inCard(e.relatedTarget) || anchor.current?.contains(e.relatedTarget as Node | null)) return;
        pressed.current = false;
        close();
    };
    const onKeyDown = (e: KeyboardEvent) => {
        if (e.key === 'Escape' && (open || timer.current)) {
            e.stopPropagation();
            close();
        } else if (e.key === 'Enter' || e.key === ' ') close();
    };

    const content = open && !disabled ? render() : null;
    return (
        <Box
            ref={anchor}
            data-hover-preview
            {...rest}
            onPointerEnter={onPointerEnter}
            onPointerLeave={onPointerLeave}
            onPointerDown={onPointerDown}
            onFocus={onFocus}
            onBlur={onBlur}
            onKeyDown={onKeyDown}
            sx={sx}
        >
            {children}
            <Popper
                open={content != null}
                anchorEl={anchor.current}
                placement="bottom-start"
                transition
                modifiers={[
                    {name: 'offset', options: {offset: [0, 4]}},
                    {name: 'flip', options: {fallbackPlacements: ['top-start']}},
                    {name: 'preventOverflow', options: {padding: 8}},
                ]}
                sx={{zIndex: Z_INDEX.tooltip}}
            >
                {({TransitionProps}) => (
                    <Fade {...TransitionProps} timeout={motion.duration.fast}>
                        <Paper
                            ref={card}
                            elevation={4}
                            data-preview-card
                            onPointerEnter={clear}
                            onClick={(e) => e.stopPropagation()}
                            sx={{
                                width: 'max-content', ...chatPreview,
                                maxHeight: 'min(360px, 50vh)', overflow: 'auto', overscrollBehavior: 'contain',
                                p: 1.25, borderRadius: radius.card, border: 1, borderColor: 'divider', userSelect: 'text', cursor: 'auto',
                            }}
                        >
                            {content}
                        </Paper>
                    </Fade>
                )}
            </Popper>
        </Box>
    );
};

// PreviewSection is one labelled text inside a preview, in monospace when it
// is code or a tool's input/output.
export const PreviewSection = ({label, text, mono = true}: {label?: string; text: string; mono?: boolean}) => (
    <Box sx={{'& + &': {mt: 1}}}>
        {label && <Typography variant="caption" component="div" sx={{color: 'text.secondary', mb: 0.25}}>{label}</Typography>}
        <Box
            component="pre"
            sx={{
                m: 0, whiteSpace: 'pre-wrap', wordBreak: 'break-word', color: 'text.primary',
                ...(mono
                    ? {...textRole.monoSmall, p: 0.75, borderRadius: radius.row, bgcolor: 'action.hover'}
                    : {fontFamily: 'inherit', fontSize: fontSizes.sm}),
            }}
        >
            {text}
        </Box>
    </Box>
);

// PreviewHint is the quiet last line of a shortened preview: the rest is a click away.
export const PreviewHint = ({children}: {children: ReactNode}) => (
    // Pinned to the card's bottom edge, so it shows before the text is scrolled to its end.
    <Typography variant="caption" component="div" data-preview-hint sx={{
        color: 'text.secondary', position: 'sticky', bottom: -10, mt: 1, mx: -1.25, mb: -1.25, px: 1.25, py: 0.75,
        bgcolor: 'background.paper', borderTop: 1, borderColor: 'divider',
    }}>{children}</Typography>
);

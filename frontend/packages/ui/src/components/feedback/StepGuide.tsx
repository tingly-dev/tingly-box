import { useState, type ReactNode } from 'react';
import { Box, Button, Typography, type SxProps, type Theme } from '@mui/material';
import { Check, HelpOutline } from '../../icons';
import { fontSizes } from '../../theme/fonts';
import Surface from '../layout/Surface';
import { iconSize } from '../../theme/iconSize';

// A page's "how it works" in three or so numbered steps, where the user acts.
// A newcomer (nothing on the page yet) gets it open; anyone else gets a quiet
// "How it works" button that unfolds the same guide in place
// (.design/workspace-home.md, "Guides").

export interface GuideStep {
    text: ReactNode;
    /** Already done: the number turns into a check and the text fades. */
    done?: boolean;
    /** The control that does this step, under its text (kept once done: the user may come back to it). */
    action?: ReactNode;
}

/** The numbered steps, with an optional next action under them. */
export function StepGuide({ steps, action, sx }: { steps: (ReactNode | GuideStep)[]; action?: ReactNode; sx?: SxProps<Theme> }) {
    const items = steps.map((s): GuideStep => (s !== null && typeof s === 'object' && 'text' in s ? s : { text: s }));
    return (
        <Surface variant="soft" sx={sx}>
            <Box component="ol" sx={{ m: 0, p: 0, listStyle: 'none', display: 'grid', gridTemplateColumns: { xs: '1fr', md: `repeat(${items.length}, 1fr)` }, gap: 2 }}>
                {items.map((s, i) => (
                    <Box component="li" key={i} sx={{ display: 'flex', gap: 1.25 }}>
                        <Box aria-hidden sx={{ flexShrink: 0, width: 22, height: 22, borderRadius: '50%', bgcolor: s.done ? 'success.main' : 'action.selected', color: s.done ? 'success.contrastText' : 'text.primary', display: 'grid', placeItems: 'center', fontSize: fontSizes.sm, fontWeight: 600 }}>
                            {s.done ? <Check sx={{ fontSize: iconSize.xs }} /> : i + 1}
                        </Box>
                        <Box sx={{ minWidth: 0 }}>
                            <Typography variant="body2" color={s.done ? 'text.disabled' : 'text.secondary'}>{s.text}</Typography>
                            {s.action && <Box sx={{ mt: 1 }}>{s.action}</Box>}
                        </Box>
                    </Box>
                ))}
            </Box>
            {action && <Box sx={{ mt: 2 }}>{action}</Box>}
        </Surface>
    );
}

/** "How it works" / "Hide guide": unfolds a page's guide for someone past the empty state. */
export function GuideButton({ open, onToggle, label, hideLabel }: { open: boolean; onToggle: () => void; label: string; hideLabel: string }) {
    return (
        <Button size="small" color="inherit" startIcon={<HelpOutline />} aria-expanded={open} onClick={onToggle} sx={{ color: open ? 'text.primary' : 'text.secondary', whiteSpace: 'nowrap' }}>
            {open ? hideLabel : label}
        </Button>
    );
}

/**
 * Whether a page's guide shows: always while the page is empty (`fresh`),
 * otherwise only after the user asks for it. `fresh` is null while loading.
 */
export function useStepGuide(fresh: boolean | null) {
    const [asked, setAsked] = useState(false);
    return {
        /** The guide is on screen. */
        shown: fresh === true || (fresh === false && asked),
        /** Offer the button (a newcomer has the guide open already). */
        offer: fresh === false,
        asked,
        toggle: () => setAsked((v) => !v),
    };
}

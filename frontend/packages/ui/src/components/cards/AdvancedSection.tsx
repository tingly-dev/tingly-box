import { Box, Collapse, Typography } from '@mui/material';
import React from 'react';
import { ExpandMore } from '../../icons';
import { motion, transition } from '../../theme/motion';

export interface AdvancedSectionProps {
    label: React.ReactNode;
    badge?: React.ReactNode;
    /** Mount the content only while open (for content that fetches or polls). Default: kept mounted. */
    unmountWhenClosed?: boolean;
    children: React.ReactNode;
}

// Collapsed-by-default disclosure for the settings most users never touch (shared by
// the agent config panels and the provider edit dialogs).
// Saved customisations stay visible through the "N customised" badge rather
// than by forcing the section open.
export const AdvancedSection: React.FC<AdvancedSectionProps> = ({ label, badge, unmountWhenClosed = false, children }) => {
    const [open, setOpen] = React.useState(false);

    return (
        <Box sx={{ mt: 2 }}>
            <Box
                component="button"
                type="button"
                aria-expanded={open}
                onClick={() => setOpen(v => !v)}
                sx={{
                    display: 'flex', alignItems: 'center', gap: 0.5, width: '100%',
                    p: 0, py: 0.75, border: 0, background: 'none', cursor: 'pointer',
                    color: 'text.secondary', font: 'inherit', textAlign: 'left',
                }}
            >
                <ExpandMore fontSize="small" sx={{ transform: open ? 'none' : 'rotate(-90deg)', transition: transition('transform', 'base') }} />
                <Typography variant="subtitle2" sx={{ color: 'inherit' }}>{label}</Typography>
                {badge != null && (
                    <Typography variant="caption" sx={{ color: 'primary.main', ml: 0.5 }}>
                        {badge}
                    </Typography>
                )}
            </Box>
            <Collapse in={open} timeout={motion.duration.base} unmountOnExit={unmountWhenClosed}>{children}</Collapse>
        </Box>
    );
};

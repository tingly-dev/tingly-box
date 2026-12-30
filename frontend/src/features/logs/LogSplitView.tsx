import { Box, Dialog, IconButton, Paper, useMediaQuery, useTheme } from '@mui/material';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Close } from '@/components/icons';
import { useBackToClose } from '@tingly/ui/hooks/useBackToClose';
import { radius } from '@tingly/ui/theme/radius';
import { container, containerRoot } from '@tingly/ui/theme/responsive';

interface LogSplitViewProps {
    active?: boolean;
    children: ReactNode;
    selection?: string | null;
    detail: ReactNode;
    onClose: () => void;
}

// Keep the table and its scroll container mounted, including in narrow Agent dialogs.
const narrow = container.below('lg');

export default function LogSplitView({ children, selection, detail, onClose, active = true }: LogSplitViewProps) {
    const { t } = useTranslation();
    const phone = useMediaQuery(useTheme().breakpoints.down('sm'));
    // A portalled Dialog escapes the inactive tab's display:none on resize.
    useBackToClose(active && !!detail, onClose, phone);
    const content = (!phone || active) && detail && (
        <>
            <IconButton
                size="small"
                aria-label={t('common.close', { defaultValue: 'Close' })}
                onClick={onClose}
                sx={{ alignSelf: 'flex-end', m: 0.5, width: phone ? 44 : 32, height: phone ? 44 : 32 }}
            >
                <Close fontSize="small" />
            </IconButton>
            <Box key={selection} sx={{ flex: 1, minHeight: 0, overflow: 'auto', overflowWrap: 'anywhere', ...containerRoot, px: 1.5, pb: 1.5 }}>
                {detail}
            </Box>
        </>
    );
    return (
        <Box sx={{ flex: 1, minHeight: 0, display: 'flex', gap: 1.5, ...containerRoot, position: 'relative' }}>
            <Box sx={{
                flex: 1, minWidth: 0, display: 'flex',
                // Shrinking the list must not reflow earlier rows above the user's scroll position.
                '& td': { whiteSpace: 'nowrap' },
                [container.below('xl')]: {
                    '& th, & td': { px: 1 },
                },
                [narrow]: { visibility: detail ? 'hidden' : 'visible' },
            }}>
                {children}
            </Box>
            {content && (phone ? (
                <Dialog
                    fullScreen open onClose={onClose}
                    slotProps={{ paper: { 'aria-label': t('layout.logs', { defaultValue: 'Logs' }) } }}
                >
                    {content}
                </Dialog>
            ) : (
                <Paper
                    component="aside"
                    variant="outlined"
                    sx={{
                        width: '50%', minWidth: 0, display: 'flex', flexDirection: 'column', borderRadius: radius.row,
                        [narrow]: { position: 'absolute', inset: 0, width: '100%' },
                    }}
                >
                    {content}
                </Paper>
            ))}
        </Box>
    );
}

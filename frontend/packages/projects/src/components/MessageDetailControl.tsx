import type { ReactNode } from 'react';
import { Box, ToggleButton, ToggleButtonGroup } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { ControlTooltip } from './ControlTooltip';
import { TranscriptFontControl } from './TranscriptFontControl';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { DetailSurface } from '../hooks/useMessageDetail';
import type { MessageDetail } from '../transcript/messageDetail';

export function MessageDetailControl({ detail, onChange, surface, start }: {
    detail: MessageDetail;
    onChange: (detail: MessageDetail) => void;
    surface: DetailSurface;
    /** At the row's left: another control above the message box (the coordinator's thread defaults), so the two share one row. */
    start?: ReactNode;
}) {
    const { t } = useTranslation('projects');
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 1, pb: 0.5 }}>
            {/* Left to right: the thread defaults (when given), the text size, then Detailed | Concise. */}
            {start && <Box sx={{ flex: 1, minWidth: 0, display: 'flex' }}>{start}</Box>}
            <TranscriptFontControl />
            <ControlTooltip title={t(surface === 'conversation' ? 'messageDetail.managerHint' : 'messageDetail.threadHint')}>
                <ToggleButtonGroup exclusive size="small" value={detail} aria-label={t('messageDetail.label')}
                    onChange={(_, next: MessageDetail | null) => next && onChange(next)}
                    sx={{ '& .MuiToggleButton-root': { py: 0.125, px: 1, fontSize: fontSizes.sm, textTransform: 'none' } }}>
                    <ToggleButton value="detailed">{t('messageDetail.detailed')}</ToggleButton>
                    <ToggleButton value="concise">{t('messageDetail.concise')}</ToggleButton>
                </ToggleButtonGroup>
            </ControlTooltip>
        </Box>
    );
}

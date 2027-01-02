import { Box, ToggleButton, ToggleButtonGroup } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
import { TranscriptFontControl } from './TranscriptFontControl';
import { pillSegments } from './project/pillStyle';
import type { DetailSurface } from '../hooks/useMessageDetail';
import type { MessageDetail } from '@tingly/transcript/messageDetail';

export function MessageDetailControl({ detail, onChange, surface }: {
    detail: MessageDetail;
    onChange: (detail: MessageDetail) => void;
    surface: DetailSurface;
}) {
    const { t } = useTranslation('projects');
    return (
        <Box sx={{ display: 'flex', justifyContent: 'flex-end', alignItems: 'center', gap: 0.5 }}>
            <TranscriptFontControl />
            <ControlTooltip title={t(surface === 'conversation' ? 'messageDetail.managerHint' : 'messageDetail.threadHint')}>
                <ToggleButtonGroup exclusive size="small" value={detail} aria-label={t('messageDetail.label')}
                    onChange={(_, next: MessageDetail | null) => next && onChange(next)}
                    sx={pillSegments('.MuiToggleButton-root')}>
                    <ToggleButton value="detailed">{t('messageDetail.detailed')}</ToggleButton>
                    <ToggleButton value="concise">{t('messageDetail.concise')}</ToggleButton>
                </ToggleButtonGroup>
            </ControlTooltip>
        </Box>
    );
}

import { ToggleButton, ToggleButtonGroup, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { fontWeights } from '@tingly/ui/theme/text';

type WorkspaceMode = 'worktree' | 'shared';

/** Both directory modes stay visible and can be selected in one click. */
export function WorkspaceModeSwitcher({ value, onChange, label, disabled = false }: {
    value: WorkspaceMode;
    onChange: (mode: WorkspaceMode) => void;
    label: string;
    disabled?: boolean;
}) {
    const { t } = useTranslation('projects');
    return (
        <ToggleButtonGroup exclusive size="small" value={value} disabled={disabled} aria-label={label}
            onChange={(_, next: WorkspaceMode | null) => { if (next) onChange(next); }}
            sx={{
                flexShrink: 0,
                '& .MuiToggleButton-root': {
                    px: 1, py: 0.5, fontSize: fontSizes.sm, textTransform: 'none', whiteSpace: 'nowrap',
                    color: 'text.secondary',
                    '&.Mui-selected:not(.Mui-disabled)': {
                        bgcolor: 'primary.main',
                        color: 'primary.contrastText',
                        fontWeight: fontWeights.semibold,
                        '&:hover': { bgcolor: 'primary.dark' },
                    },
                    '&.Mui-focusVisible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: 2 },
                    '&.Mui-disabled': { color: 'text.disabled' },
                },
            }}>
            <Tooltip describeChild disableHoverListener={disabled} title={t('threadSettings.workspaceHelp.worktree')}>
                <ToggleButton value="worktree">git worktree</ToggleButton>
            </Tooltip>
            <Tooltip describeChild disableHoverListener={disabled} title={t('threadSettings.workspaceHelp.shared')}>
                <ToggleButton value="shared">shared dir</ToggleButton>
            </Tooltip>
        </ToggleButtonGroup>
    );
}

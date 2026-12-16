import { MenuItem, Select, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceContent } from '@tingly/ui';
import { api, unwrap } from '../../client';
import { ExpandMore, Lock } from '../icons';
import { composerPickerLabelSx, composerPickerMenuProps, composerPickerSx } from '../composerPicker';

interface Props {
    value: string;
    modes: string[];
    onChange: (mode: string) => void;
    disabled?: boolean;
    allowInherit?: boolean;
    defaultLabel?: string;
    defaultDisplayLabel?: string;
    label?: string;
}

/**
 * The permission mode of a session, as a quiet picker in the message box's
 * strip. Empty means the default (edits run, anything else asks).
 */
export function PermissionModeSelect({ value, modes, onChange, disabled, allowInherit = true, defaultLabel, defaultDisplayLabel, label }: Props) {
    const { t } = useTranslation('projects');
    const inherit = defaultLabel || t('session.permissionDefault');
    return (
        <Select
            disabled={disabled}
            size="small"
            variant="standard"
            disableUnderline
            IconComponent={ExpandMore}
            displayEmpty
            inputProps={{ 'aria-label': label || t('session.permissions') }}
            value={value}
            onChange={(e) => { if (!disabled) onChange(e.target.value); }}
            renderValue={(v) => (
                <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
                    <Lock />
                    <Typography noWrap sx={composerPickerLabelSx}>{v ? t(`session.mode.${v}`, { defaultValue: v }) : (defaultDisplayLabel || inherit)}</Typography>
                </Stack>
            )}
            sx={composerPickerSx}
            MenuProps={composerPickerMenuProps}
        >
            {allowInherit && <MenuItem value=""><MenuChoiceContent selected={!value} label={inherit} /></MenuItem>}
            {modes.map((m) => <MenuItem key={m} value={m}><MenuChoiceContent selected={value === m} label={t(`session.mode.${m}`, { defaultValue: m })} /></MenuItem>)}
        </Select>
    );
}

let permissionModes: Promise<string[]> | null = null;

/**
 * The selectable modes, from the server. The list is fixed for the server's
 * build, so it is read once per page load and shared by every page that
 * offers the picker; a failed read is asked again next time.
 */
export function loadPermissionModes(): Promise<string[]> {
    if (!permissionModes) {
        const read = unwrap(api.GET('/api/v1/projects/threads/permission-modes')).then((r) => r.modes);
        permissionModes = read;
        read.catch(() => { if (permissionModes === read) permissionModes = null; });
    }
    return permissionModes.then((modes) => [...modes]);
}

/** Forgets the read list (tests that serve different modes). */
export function resetPermissionModes(): void {
    permissionModes = null;
}

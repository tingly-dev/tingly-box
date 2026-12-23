import { MenuItem, Select, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceContent } from '@tingly/ui';
import { api, onHost, unwrap } from '../../client';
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
            {(value && !modes.includes(value) ? [...modes, value] : modes).map((m) => <MenuItem key={m} value={m}><MenuChoiceContent selected={value === m} label={t(`session.mode.${m}`, { defaultValue: m })} /></MenuItem>)}
        </Select>
    );
}

const permissionModes = new Map<string, Promise<string[]>>();

/** The modes a thread is offered, in order of how much runs unasked: ask for everything, auto, never ask (`.design/coordinator-composer-status.md`). */
export const THREAD_PERMISSION_MODES = ['default', 'auto', 'bypassPermissions'];

/**
 * The selectable modes: the server's, narrowed to THREAD_PERMISSION_MODES. The list is fixed for the server's
 * build, so it is read once per page load and shared by every page that
 * offers the picker; a failed read is asked again next time. `host` reads a
 * remote host's (its build may differ); this machine's by default.
 */
export function loadPermissionModes(host?: string): Promise<string[]> {
    const key = host ?? '';
    let modes = permissionModes.get(key);
    if (!modes) {
        const read = unwrap(api.GET('/api/v1/projects/threads/permission-modes', onHost(host))).then((r) => r.modes);
        modes = read;
        permissionModes.set(key, read);
        read.catch(() => { if (permissionModes.get(key) === read) permissionModes.delete(key); });
    }
    // Plan and accept-edits stay the server's; threads offer the three levels it supports.
    return modes.then((list) => THREAD_PERMISSION_MODES.filter((m) => list.includes(m)));
}

/** Forgets the read lists (tests that serve different modes). */
export function resetPermissionModes(): void {
    permissionModes.clear();
}

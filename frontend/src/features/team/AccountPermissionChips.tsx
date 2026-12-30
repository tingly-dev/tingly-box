import { iconSize } from '@tingly/ui/theme/iconSize';
import { Stack, Tooltip } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { useTranslation } from 'react-i18next';
import { Check as IconCheck } from '@/components/icons';
import { ACCOUNT_PERMISSIONS, type AccountPermissionDescriptor } from './accountPermissions';

interface AccountPermissionChipsProps {
    /** Row subject, for accessible labels ("Platform CI Read quota"). */
    accountName: string;
    /** Granted permission keys for this account; absent on older responses. */
    permissions?: string[];
    /** Grant / revoke one key. Unknown keys are never passed here; not needed when readOnly. */
    onToggle?: (permission: string) => void;
    /** One request in flight for this account: all its chips are disabled. */
    busy?: boolean;
    /** Table summary: show state without offering a second edit path. */
    readOnly?: boolean;
    /** Override the catalog (tests / future grouped rows). */
    descriptors?: readonly AccountPermissionDescriptor[];
}

/**
 * One chip per catalog permission, so N permissions wrap instead of becoming N
 * switches. Off is a grey outline (click to grant); on is filled with a check
 * (click to revoke). Stored keys this build does not know render read-only.
 */
const AccountPermissionChips: React.FC<AccountPermissionChipsProps> = ({
    accountName,
    permissions,
    onToggle,
    busy = false,
    readOnly = false,
    descriptors = ACCOUNT_PERMISSIONS,
}) => {
    const { t } = useTranslation();
    const granted = new Set(permissions ?? []);
    const known = new Set(descriptors.map((descriptor) => descriptor.key));
    const unknown = (permissions ?? []).filter((key) => !known.has(key));

    return (
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            {descriptors.map((descriptor) => {
                const on = granted.has(descriptor.key);
                return (
                    <Tooltip key={descriptor.key} title={t(descriptor.hintKey)} placement="top">
                        <Tag label={t(descriptor.labelKey)} tone={on ? 'primary' : 'neutral'} look={on ? 'soft' : 'outline'} icon={on ? <IconCheck sx={{ fontSize: iconSize.xs }} /> : undefined} onClick={readOnly || !onToggle ? undefined : () => onToggle(descriptor.key)} disabled={!readOnly && busy} aria-pressed={on} aria-label={`${accountName} ${t(descriptor.labelKey)}`} sx={{ cursor: readOnly ? 'default' : 'pointer' }} />
                    </Tooltip>
                );
            })}
            {unknown.map((key) => (
                <Tooltip key={key} title={t('sharingKeys.permission.unknownHint')} placement="top">
                    <Tag label={key} look="outline" aria-label={`${accountName} ${key}`} sx={{ color: 'text.disabled' }} />
                </Tooltip>
            ))}
        </Stack>
    );
};

export default AccountPermissionChips;

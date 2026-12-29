import { iconSize } from '@tingly/ui/theme/iconSize';
import { Box, IconButton, Popover, Tooltip, Typography } from '@mui/material';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Shield as IconShield } from '@/components/icons';
import AccountPermissionChips from './AccountPermissionChips';
import { ACCOUNT_PERMISSIONS, type AccountPermissionDescriptor } from './accountPermissions';

interface AccountPermissionsButtonProps {
    accountName: string;
    permissions?: string[];
    onToggle: (permission: string) => void;
    busy?: boolean;
    descriptors?: readonly AccountPermissionDescriptor[];
}

/**
 * One action in a key row's action cluster. The shield opens a small permission
 * menu, so the row keeps a single control however many permissions exist; the
 * badge and primary tint show at a glance that this account has some.
 */
const AccountPermissionsButton: React.FC<AccountPermissionsButtonProps> = ({
    accountName,
    permissions,
    onToggle,
    busy = false,
    descriptors = ACCOUNT_PERMISSIONS,
}) => {
    const { t } = useTranslation();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const granted = new Set(permissions ?? []);
    const grantedCount = descriptors.filter((descriptor) => granted.has(descriptor.key)).length;

    return (
        <>
            <Tooltip title={t('sharingKeys.permission.column')}>
                <IconButton
                    size="small"
                    aria-label={`${accountName} ${t('sharingKeys.permission.column')}`}
                    aria-haspopup="true"
                    aria-expanded={Boolean(anchor)}
                    // Same convention as the limits icon: primary once the
                    // account has something to show, neutral otherwise.
                    color={grantedCount > 0 ? 'primary' : 'default'}
                    onClick={(event) => setAnchor(event.currentTarget)}
                >
                    <IconShield sx={{ fontSize: iconSize.md }} />
                </IconButton>
            </Tooltip>
            <Popover
                open={Boolean(anchor)}
                anchorEl={anchor}
                onClose={() => setAnchor(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                <Box sx={{ p: 1.5, minWidth: 220 }}>
                    <Typography variant="subtitle2" sx={{ mb: 1 }}>{t('sharingKeys.permission.column')}</Typography>
                    <AccountPermissionChips
                        accountName={accountName}
                        permissions={permissions}
                        onToggle={(permission) => onToggle(permission)}
                        busy={busy}
                        descriptors={descriptors}
                    />
                </Box>
            </Popover>
        </>
    );
};

export default AccountPermissionsButton;

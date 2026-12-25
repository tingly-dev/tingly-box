// Per-account permissions shown on sharing-key rows.
//
// Keep in sync with the catalog in internal/typ/account_permission.go: that is
// the source of truth for which keys are valid; this list adds the i18n
// labels. A key the backend knows but this list does not (or vice versa) still
// round-trips: unknown stored keys render read-only.
export interface AccountPermissionDescriptor {
    key: string;
    labelKey: string;
    hintKey: string;
}

export const ACCOUNT_PERMISSIONS: readonly AccountPermissionDescriptor[] = [
    {
        key: 'quota.read',
        labelKey: 'sharingKeys.permission.quotaRead',
        hintKey: 'sharingKeys.permission.quotaReadHint',
    },
];

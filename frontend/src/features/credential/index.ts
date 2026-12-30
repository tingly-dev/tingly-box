// Public modules of the credential domain (.design/frontend-refactor.md §5): the files other domains
// and shared code may import, directly by path (`@/features/credential/<module>`). Everything else in
// this folder is internal; scripts/check-feature-boundaries.mjs enforces it. This file is a list,
// not a barrel: nothing imports it.
export const publicModules = [
    'ProviderQuotaPanel',
    'QuotaBarItem',
    'QuotaRawResponseButton',
    'QuotaRing',
    'TokenResetSuccessAlert',
    'quotaFreshness',
    'useCredentialList',
    'useQuotaBars',
] as const;

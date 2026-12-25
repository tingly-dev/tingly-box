// Public modules of the provider domain (.design/frontend-refactor.md §5): the files other domains
// and shared code may import, directly by path (`@/features/provider/<module>`). Everything else in
// this folder is internal; scripts/check-feature-boundaries.mjs enforces it. This file is a list,
// not a barrel: nothing imports it.
export const publicModules = [
    'ConnectAIDialogs',
    'ConnectProviderDialog',
    'OAuthDialog',
    'cloud/cloudCredentialSchema',
    'provider-form-dialog/ProviderFormLayout',
    'provider-form-dialog/validation',
    'useProviderDialog',
    'useProviderEditDialog',
] as const;

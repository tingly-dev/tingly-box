import type { Provider } from '@/types/provider';

// Virtual models route through other providers, and the builtin Infer
// providers serve local models; neither supplies a credential.
export const isCredentialProvider = (provider: Pick<Provider, 'auth_type'>): boolean =>
    provider.auth_type !== 'vmodel' && provider.auth_type !== 'infer';

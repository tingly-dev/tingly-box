// Which provider auth types carry multi-field cloud credentials. Shared by the provider
// catalog (services/serviceProviders) and the provider dialogs, so it lives outside both.

/** Auth types that use multi-field cloud credentials. */
export const CLOUD_AUTH_TYPES = ['aws_sigv4', 'gcp_sa', 'azure_key'] as const;

export function isCloudAuthType(authType?: string | null): boolean {
    return !!authType && (CLOUD_AUTH_TYPES as readonly string[]).includes(authType);
}

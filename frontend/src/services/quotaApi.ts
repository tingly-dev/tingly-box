// Provider quota reads and refreshes, typed by the OpenAPI client. Every call
// throws ApiError on failure (`status` 404 means the provider has no quota),
// the control-plane contract (.design/frontend-data-loading.md).
//
// The generated schema types a quota as plain strings where the app's
// ProviderQuota (types/quota.ts) narrows them to the values the backend sends,
// so results are cast to the app types here, once (the same boundary botApi keeps).
import type { ProviderQuota } from '@/types/quota';
import { controlRequest } from './openapi';
import { readOnlyFetch } from './coalescedFetch';

export interface QuotaRewardAnswer {
    status: string;
    message?: string;
    usage?: ProviderQuota;
}

/** Cached quota for several providers. A POST that only reads, so it leaves cached reads alone. */
export const quotaBatch = (providerUuids: string[]) =>
    controlRequest((client, headers) => client.POST('/api/v1/provider-quota/batch', {
        headers,
        body: { provider_uuids: providerUuids },
        fetch: readOnlyFetch,
    })) as Promise<{ data?: Record<string, ProviderQuota> }>;

/** One provider's cached quota. */
export const getQuota = (providerUuid: string) =>
    controlRequest((client, headers) => client.GET('/api/v1/provider-quota/{uuid}', {
        headers,
        params: { path: { uuid: providerUuid } },
    })) as Promise<ProviderQuota>;

/** Re-read one provider upstream; a refused upstream still answers 200 with last_error set. */
export const refreshQuota = (providerUuid: string) =>
    controlRequest((client, headers) => client.POST('/api/v1/provider-quota/{uuid}/refresh', {
        headers,
        params: { path: { uuid: providerUuid } },
    })) as Promise<ProviderQuota>;

/** Re-read every provider upstream in one call. */
export const refreshAllQuotas = () =>
    controlRequest((client, headers) => client.POST('/api/v1/provider-quota/refresh', { headers })) as Promise<{ data?: ProviderQuota[] }>;

/** Spend one reward (a reset card). A refusal throws ApiError whose `body` says whether it was spent. */
export const spendQuotaReward = (providerUuid: string, rewardId: string) =>
    controlRequest((client, headers) => client.POST('/api/v1/provider-quota/{uuid}/rewards/{id}/use', {
        headers,
        params: { path: { uuid: providerUuid, id: rewardId } },
    })) as Promise<QuotaRewardAnswer>;

export interface QuotaHistoryQuery {
    start_time: string;
    end_time: string;
    limit?: number;
    daily?: boolean;
    provider?: string;
}

/** Quota snapshots over a time range. */
export const quotaHistory = (query: QuotaHistoryQuery) =>
    controlRequest((client, headers) => client.GET('/api/v1/provider-quota/history', {
        headers,
        params: { query },
    })) as Promise<{ data?: ProviderQuota[] }>;

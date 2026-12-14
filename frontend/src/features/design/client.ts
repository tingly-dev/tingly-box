import { fetchUIAPI } from '@/services/api';
import { getApiBaseUrl } from '@/utils/protocol';
// @ts-ignore Optional until the public SDK release. Vite excludes this page in normal builds.
import { createDesignClient } from '@tingly-dev/tingly-design/client';

// @ts-ignore Optional until the public SDK release.
import { backendSupports } from '@tingly-dev/tingly-design/contract';
export const connect = async () => {
    if (await getApiBaseUrl() !== window.location.origin) throw new Error('Design requires a same-origin host');
    await fetchUIAPI('/design/session', { method: 'POST' });
    return createDesignClient({ baseUrl: `${window.location.origin}/api/v1/design/` });
};

export async function readProjects(sdk: Awaited<ReturnType<typeof connect>>) {
    const info = await sdk.health();
    const list = backendSupports(info.backendCapabilities, 'projects') ? await sdk.projects() : [];
    return { info, list };
}

import { matchPath } from 'react-router-dom';
import type { BootFlags } from '@/contexts/AuthContext';
import { USER_TOKEN_KEY, VALIDATE_PATH } from '@/services/authState';
import { getControlApiClient, resetControlApiClient } from '@/services/openapi';
import { localStore } from '@/utils/browserStorage';
import { loginDestination, saveLoginReturn } from './returnLocation';

export type DesktopSession = { token: string; flags: BootFlags | null };

// Bound both the Wails port lookup and the HTTP request. A failed WebKit
// network process can leave a promise pending even after the server replied.
async function validate(token: string) {
    const controller = new AbortController();
    const request = async () => {
        const client = await getControlApiClient();
        return client.GET(VALIDATE_PATH, {
            headers: { Authorization: 'Bearer ' + token },
            signal: controller.signal,
            // A timed-out request must not be shared with the next attempt.
            fetch: window.fetch.bind(window),
        });
    };
    let timer: number | undefined;
    try {
        return await Promise.race([request(), new Promise<never>((_, reject) => {
            timer = window.setTimeout(() => {
                controller.abort();
                reject(new Error('Desktop login timed out'));
            }, 5000);
        })]);
    } finally {
        window.clearTimeout(timer);
    }
}

// Both Wails windows start at a token link. Keep index.html's boot indicator
// until validation finishes, then mount the providers once at the final URL.
export async function desktopLogin(): Promise<DesktopSession | undefined> {
    const token = matchPath('/login/:token', location.pathname)?.params.token;
    if (!token) return;
    const target = loginDestination(location);
    let reason = 'validationFailed';
    for (let attempt = 0; attempt < 2; attempt++) {
        try {
            const { response, data } = await validate(token);
            if (response.ok) {
                if (!localStore.set(USER_TOKEN_KEY, token)) break;
                history.replaceState(history.state, '', target);
                saveLoginReturn(null);
                return { token, flags: data?.flags ?? null };
            }
            if (response.status === 401 || response.status === 403) {
                reason = 'invalidToken';
                break;
            }
            if (response.status < 500) break;
        } catch {
            resetControlApiClient();
        }
    }
    history.replaceState(history.state, '', '/login?' + new URLSearchParams({ next: target, reason }));
}

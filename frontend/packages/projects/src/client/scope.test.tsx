import { renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { createProjectsApi, setApiFetch } from './index';
import { ApiScopeProvider, useApi } from './scope';

describe('Projects backends', () => {
    afterEach(() => setApiFetch(undefined));

    it('sends a remote backend\'s requests under its prefix, through the host\'s fetch', async () => {
        const seen: string[] = [];
        setApiFetch(async (input) => {
            seen.push(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url);
            return new Response(JSON.stringify({ projects: [] }), { headers: { 'Content-Type': 'application/json' } });
        });
        // The browser resolves the relative prefix against the page; the test
        // environment has no page origin, so it names one.
        const remote = createProjectsApi('remote:dev', 'http://box/api/v1/remote-hosts/dev/proxy');
        await remote.api.GET('/api/v1/projects');
        await remote.apiFetch('/api/v1/projects/threads/t-1/attachments/file?path=a.png');
        expect(seen).toEqual([
            'http://box/api/v1/remote-hosts/dev/proxy/api/v1/projects',
            'http://box/api/v1/remote-hosts/dev/proxy/api/v1/projects/threads/t-1/attachments/file?path=a.png',
        ]);
    });

    it('scopes the pages below a provider; without one they use this box', () => {
        const remote = createProjectsApi('remote:dev', '/x');
        expect(renderHook(() => useApi()).result.current.key).toBe('local');
        const wrapper = ({ children }: { children: ReactNode }) => <ApiScopeProvider value={remote}>{children}</ApiScopeProvider>;
        expect(renderHook(() => useApi(), { wrapper }).result.current).toBe(remote);
    });
});

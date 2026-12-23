// The Projects UI reads profiles and models only through the Projects API
// (.design/remote-hosts.md D15). The remote-hosts gateway forwards Projects
// routes alone, so a picker or quota read that went to /api/v1/scenario/…
// would answer with this machine's profiles on a remote project. This fails
// when one does: statically, for every file of the Projects UI, and at run
// time, for the calls the launch picker and the quota views make on a remote
// host's page.
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '@tingly/projects';
import { MachineProvider } from '../../../packages/projects/src/host/machine';
import { sessionSlots } from './session/sessionSlots';

const calls = vi.hoisted(() => [] as { path: string; query: Record<string, unknown> }[]);
vi.mock('@/services/openapi', () => ({
    controlApi: async (request: (client: unknown, headers: Record<string, string>) => Promise<unknown>) => request({
        GET: async (path: string, opts?: { params?: { query?: Record<string, unknown> } }) => {
            calls.push({ path, query: opts?.params?.query ?? {} });
            if (path.endsWith('/profiles')) return { success: true, data: [{ id: 'p1', name: 'Profile one', unified: false }] };
            if (path.endsWith('/models')) return { success: true, data: { unified: false, tiers: [{ alias: '', model: 'cc', provider_name: 'A', provider_model: 'glm' }] } };
            return { scenario: 'claude_code', quota: [] };
        },
    }, {}),
}));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key, i18n: { language: 'en' } }) }));

afterEach(() => {
    cleanup();
    calls.length = 0;
});

// Profile and model reads are the Projects API's: its prefix, on the page's machine.
function expectProjectsCallsOn(host: string) {
    expect(calls.length).toBeGreaterThan(0);
    for (const c of calls) {
        expect(c.path, c.path).toMatch(/^\/api\/v1\/projects\//);
        expect(c.query.host, c.path).toBe(host);
    }
}

describe('profile and model reads of the Projects UI', () => {
    it('go to the Projects aliases for the remote host the picker is on', async () => {
        const thread = { id: 'dev~t1', profile: 'p1', model: '' } as Thread;
        render(<MachineProvider host="dev">
            {sessionSlots.launchPickers!({ value: { profile: '', model: '' }, onChange: vi.fn() })}
            {sessionSlots.railCards!({ thread, launch: { profile: 'p1', model: '' } })}
            {sessionSlots.quotaRing!({ session: thread, events: [] })}
        </MachineProvider>);
        fireEvent.click(await screen.findByRole('button', { name: /glm/ }));
        fireEvent.click(await screen.findByText('Configuration profile'));
        fireEvent.click(screen.getByText('Profile one'));
        await waitFor(() => expect(calls.some((c) => c.query.profile === 'p1' && c.path.endsWith('/models'))).toBe(true));
        expect(new Set(calls.map((c) => c.path))).toEqual(new Set([
            '/api/v1/projects/profiles', '/api/v1/projects/profiles/models', '/api/v1/projects/profiles/route',
        ]));
        expectProjectsCallsOn('dev');
    });
});

// Every source file of the Projects UI: the package and Tingly Box's parts of
// its pages (the host shell and slots, the picker they render and its reads).
const sources = {
    ...import.meta.glob('../../../packages/projects/src/**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true }),
    ...import.meta.glob('./**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true }),
    ...import.meta.glob(['../../components/claudeCode/ModelProfileSelect.tsx', '../../services/projectsProfileApi.ts'], { query: '?raw', import: 'default', eager: true }),
} as Record<string, string>;

describe('the Projects UI source', () => {
    const files = Object.entries(sources).filter(([f]) => !/\.(test|spec)\.tsx?$/.test(f) && !f.endsWith('schema.d.ts'));

    it('is all scanned', () => {
        expect(files.length).toBeGreaterThan(100);
        expect(files.some(([f]) => f.endsWith('ModelProfileSelect.tsx'))).toBe(true);
    });

    it('names no profile, scenario or model route outside the Projects API', () => {
        // The standalone app's own connection routes are Projects' too (projects/openapi.json).
        const projectsOwn = new Set(['/api/v1/models', '/api/v1/settings/models']);
        const offenders = files.flatMap(([file, text]) => [...text.matchAll(/\/api\/v\d+\/[\w/{}.-]*/g)]
            .map((m) => m[0])
            .filter((p) => /profile|scenario|model|quota/i.test(p) && !p.startsWith('/api/v1/projects/') && !projectsOwn.has(p))
            .map((p) => `${file}: ${p}`));
        expect(offenders).toEqual([]);
    });

    it("imports none of Tingly Box's profile services", () => {
        const borrowed = /from\s+['"](@\/services\/(profileApi|api|scenarioApi)|@\/contexts\/ProfileContext)['"]/;
        expect(files.filter(([, text]) => borrowed.test(text)).map(([f]) => f)).toEqual([]);
    });
});

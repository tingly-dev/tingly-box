import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enrichBotsWithCapabilities } from './botApi';
import { resetControlApiClient } from './openapi';
import type { BotSettings } from '@/types/bot';

vi.mock('@/utils/protocol', () => ({ getApiBaseUrl: async () => 'https://example.test' }));

const bots: BotSettings[] = [
    { uuid: 'bot-a', name: 'A', platform: 'telegram' } as BotSettings,
    { uuid: 'bot-b', name: 'B', platform: 'telegram' } as BotSettings,
];

describe('enrichBotsWithCapabilities', () => {
    beforeEach(() => {
        resetControlApiClient();
        localStorage.setItem('user_auth_token', 'synthetic-test-token');
    });

    afterEach(() => {
        vi.unstubAllGlobals();
        localStorage.clear();
    });

    it('reads every bot capability in one batch request and joins it back', async () => {
        const fetchMock = vi.fn(async (_input: RequestInfo | URL) => Response.json({
            bots: [
                { bot_uuid: 'bot-a', bot_running: true, capabilities: [{ bot_uuid: 'bot-a', capability: 'notify', enabled: true }] },
                { bot_uuid: 'bot-b', bot_running: false, capabilities: [] },
            ],
        }));
        vi.stubGlobal('fetch', fetchMock);

        const enriched = await enrichBotsWithCapabilities(bots);

        expect(fetchMock).toHaveBeenCalledTimes(1);
        const requested = new URL(String(fetchMock.mock.calls[0][0]));
        expect(requested.pathname).toBe('/api/v1/bots/capabilities');
        expect(requested.searchParams.get('bots')).toBe('bot-a,bot-b');
        expect(enriched[0].capabilities).toEqual([{ bot_uuid: 'bot-a', capability: 'notify', enabled: true }]);
        expect(enriched[1].capabilities).toEqual([]);
    });

    it('leaves every bot without capabilities when the batch fails', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => Response.json({ error: 'boom' }, { status: 500 })));

        const enriched = await enrichBotsWithCapabilities(bots);

        expect(enriched.map((bot) => bot.capabilities)).toEqual([[], []]);
    });

    it('does not call the API for an empty list', async () => {
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);

        expect(await enrichBotsWithCapabilities([])).toEqual([]);
        expect(fetchMock).not.toHaveBeenCalled();
    });
});

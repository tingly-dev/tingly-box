import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import RequestsView from './RequestsView';
import { teamApi } from '@/services/teamApi';

// A Team scope reads Team's member usage (T6).
vi.mock('@/services/api', () => ({ default: { getUsageRecords: vi.fn() } }));
vi.mock('@/services/teamApi', () => ({ teamApi: { memberUsageRecords: vi.fn() } }));
vi.mock('@/components/ProviderLogo', () => ({ ProviderLabel: ({ children }: { children: React.ReactNode }) => <>{children}</> }));
vi.mock('react-i18next', async (importOriginal) => ({
    ...(await importOriginal<typeof import('react-i18next')>()),
    useTranslation: () => ({ t: (key: string, options?: { defaultValue?: string }) => options?.defaultValue ?? key }),
}));

afterEach(cleanup);

const params = { start_time: 's', end_time: 'e', provider: 'all', model: 'all', scenario: 'all' };

describe('RequestsView', () => {
    it('lists a whole Team by team_id and names the account of each request', async () => {
        vi.mocked(teamApi.memberUsageRecords).mockResolvedValue({
            data: [{ id: 1, user_id: 'user-ci', team_id: 'team-p', provider_uuid: 'p', provider_name: 'OpenAI', model: 'gpt', scenario: 'team', timestamp: new Date().toISOString(), input_tokens: 1, output_tokens: 1, total_tokens: 2, cache_read_tokens: 0, status: 'success', latency_ms: 10, streamed: false }],
            meta: { total: 1 },
        });
        render(<RequestsView queryParams={{ ...params, user: 'team:team-p' }} accountLabel={(id, owner) => (id === 'user-ci' && owner === 'team-p' ? 'Platform CI' : id)} />);
        await waitFor(() => expect(teamApi.memberUsageRecords).toHaveBeenCalled());
        const [teamId, query] = vi.mocked(teamApi.memberUsageRecords).mock.calls[0];
        expect(teamId).toBe('team-p');
        expect(query).not.toHaveProperty('user_id');
        expect(await screen.findByText('Platform CI')).toBeInTheDocument();
        expect(screen.getByRole('columnheader', { name: 'Account' })).toBeInTheDocument();
    });
});

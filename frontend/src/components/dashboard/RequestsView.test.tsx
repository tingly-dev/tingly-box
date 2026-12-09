import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import RequestsView from './RequestsView';
import api from '@/services/api';

vi.mock('@/services/api', () => ({ default: { getUsageRecords: vi.fn() } }));
vi.mock('@/components/ProviderLogo', () => ({ ProviderLabel: ({ children }: { children: React.ReactNode }) => <>{children}</> }));
vi.mock('react-i18next', async (importOriginal) => ({
    ...(await importOriginal<typeof import('react-i18next')>()),
    useTranslation: () => ({ t: (key: string, options?: { defaultValue?: string }) => options?.defaultValue ?? key }),
}));

afterEach(cleanup);

const params = { start_time: 's', end_time: 'e', provider: 'all', model: 'all', scenario: 'all' };

describe('RequestsView', () => {
    it('lists a whole Team by team_id and names the account of each request', async () => {
        vi.mocked(api.getUsageRecords).mockResolvedValue({
            data: [{ id: 1, user_id: 'user-ci', provider_uuid: 'p', provider_name: 'OpenAI', model: 'gpt', scenario: 'team', timestamp: new Date().toISOString(), input_tokens: 1, output_tokens: 1, total_tokens: 2, cache_read_tokens: 0, status: 'success', latency_ms: 10, streamed: false }],
            meta: { total: 1 },
        });
        render(<RequestsView queryParams={{ ...params, user: 'team:team-p' }} accountLabel={(id) => (id === 'user-ci' ? 'Platform CI' : id)} />);
        await waitFor(() => expect(api.getUsageRecords).toHaveBeenCalled());
        const query = vi.mocked(api.getUsageRecords).mock.calls[0][0];
        expect(query).toMatchObject({ team_id: 'team-p' });
        expect(query).not.toHaveProperty('user_id');
        expect(await screen.findByText('Platform CI')).toBeInTheDocument();
        expect(screen.getByRole('columnheader', { name: 'Account' })).toBeInTheDocument();
    });
});

import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/services/api';
import { TeamProvider, useTeamContext } from '@/contexts/TeamContext';

vi.mock('@/services/api', () => ({ api: { listTeams: vi.fn() } }));

afterEach(cleanup);
beforeEach(() => { vi.clearAllMocks(); });

let ctx: ReturnType<typeof useTeamContext>;
const loadingSeen: boolean[] = [];
function Probe() {
    ctx = useTeamContext();
    loadingSeen.push(ctx.loading);
    return <span>{ctx.loading ? 'loading' : ctx.teams.map((team) => team.name).join(',') || ctx.error}</span>;
}

const teams = (...names: string[]) => ({ success: true, data: { teams: names.map((name, i) => ({ id: String(i), name, enabled: true })) } });

describe('TeamProvider', () => {
    it('shows loading for the first read only; a refresh swaps the list in place', async () => {
        vi.mocked(api.listTeams).mockResolvedValueOnce(teams('Core') as never);
        render(<TeamProvider><Probe /></TeamProvider>);
        await screen.findByText('Core');

        loadingSeen.length = 0;
        vi.mocked(api.listTeams).mockResolvedValueOnce(teams('Core', 'Ops') as never);
        await act(async () => { await ctx.refresh(); });
        expect(screen.getByText('Core,Ops')).toBeInTheDocument();
        expect(loadingSeen).not.toContain(true);
    });

    it('a retry after a failed first read shows loading again', async () => {
        vi.mocked(api.listTeams).mockResolvedValueOnce({ success: false, error: { message: 'down' } } as never);
        render(<TeamProvider><Probe /></TeamProvider>);
        await screen.findByText('down');

        loadingSeen.length = 0;
        let finish!: (v: unknown) => void;
        vi.mocked(api.listTeams).mockReturnValueOnce(new Promise((r) => { finish = r; }) as never);
        let pending!: Promise<void>;
        act(() => { pending = ctx.refresh(); });
        expect(screen.getByText('loading')).toBeInTheDocument();
        await act(async () => { finish(teams('Core')); await pending; });
        await waitFor(() => expect(screen.getByText('Core')).toBeInTheDocument());
    });
});

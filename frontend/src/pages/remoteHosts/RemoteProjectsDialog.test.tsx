import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import RemoteProjectsDialog from './RemoteProjectsDialog';
import { remoteHostsApi } from '@/features/remoteHosts/api';
import type { RemoteHostStatus } from '@/features/remoteHosts/types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));
vi.mock('@/features/remoteHosts/api', () => ({
    remoteHostsApi: { projects: vi.fn(), setProjects: vi.fn() },
}));
afterEach(() => {
    cleanup();
    vi.mocked(remoteHostsApi.projects).mockReset();
    vi.mocked(remoteHostsApi.setProjects).mockReset();
});

const host = (over: Partial<RemoteHostStatus> = {}): RemoteHostStatus => ({
    id: 'dev-box',
    name: 'dev-box',
    enabled: true,
    state: 'online',
    ssh: 'alice@dev-box.lan:22',
    remote: 'http://127.0.0.1:12580',
    ssh_host: 'dev-box.lan',
    ssh_port: 22,
    ssh_user: 'alice',
    ssh_auth: 'agent',
    endpoint: '127.0.0.1:12580',
    has_token: true,
    has_password: false,
    has_passphrase: false,
    projects: [{ id: 'payments-api', name: 'payments-api', type: 'project' }],
    ...over,
});

const candidates = [
    { id: 'payments-api', name: 'payments-api', type: 'project' as const },
    { id: 'docs', name: 'docs', type: 'project' as const },
    { id: 'infra', name: 'infra', type: 'project' as const },
];

it('lists the remote projects, starts from the chosen ones and saves only what is ticked', async () => {
    vi.mocked(remoteHostsApi.projects).mockResolvedValue({ projects: candidates });
    const saved = host({ projects: candidates.filter((p) => p.id !== 'docs') });
    vi.mocked(remoteHostsApi.setProjects).mockResolvedValue({ host: saved });
    const onSaved = vi.fn();
    render(<RemoteProjectsDialog open host={host()} onClose={() => {}} onSaved={onSaved} />);

    expect(await screen.findByText('docs')).toBeInTheDocument();
    const boxes = () => screen.getAllByRole('checkbox') as HTMLInputElement[];
    await waitFor(() => expect(boxes()).toHaveLength(3));
    expect(boxes().map((b) => b.checked)).toEqual([true, false, false]);

    fireEvent.click(screen.getByText('infra'));
    expect(boxes().map((b) => b.checked)).toEqual([true, false, true]);
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.picker.save' }));

    await waitFor(() => expect(remoteHostsApi.setProjects).toHaveBeenCalledWith('dev-box', [
        { id: 'payments-api', name: 'payments-api', type: 'project' },
        { id: 'infra', name: 'infra', type: 'project' },
    ]));
    expect(onSaved).toHaveBeenCalledWith(saved);
});

it('offline, edits the chosen list without asking the remote', async () => {
    const off = host({ state: 'reconnecting' });
    vi.mocked(remoteHostsApi.setProjects).mockResolvedValue({ host: { ...off, projects: [] } });
    const onSaved = vi.fn();
    render(<RemoteProjectsDialog open host={off} onClose={() => {}} onSaved={onSaved} />);

    expect(screen.getByText('remoteHosts.picker.offline')).toBeInTheDocument();
    expect(remoteHostsApi.projects).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('payments-api'));
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.picker.save' }));

    await waitFor(() => expect(remoteHostsApi.setProjects).toHaveBeenCalledWith('dev-box', []));
    expect(onSaved).toHaveBeenCalled();
});

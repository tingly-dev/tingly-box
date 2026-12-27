import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import RemoteHostDialog from './RemoteHostDialog';
import { remoteHostsApi } from './api';
import type { RemoteHostStatus } from './types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));
vi.mock('./api', () => ({
    remoteHostsApi: { sshConfig: vi.fn(), create: vi.fn(), update: vi.fn(), testNew: vi.fn(), testExisting: vi.fn(), trust: vi.fn() },
}));
beforeEach(() => {
    vi.mocked(remoteHostsApi.sshConfig).mockResolvedValue({ path: '~/.ssh/config', hosts: [] });
});
afterEach(() => {
    cleanup();
    vi.clearAllMocks();
});

const host = (over: Partial<RemoteHostStatus> = {}): RemoteHostStatus => ({
    id: 'gpu-rig',
    name: 'gpu-rig',
    enabled: true,
    state: 'online',
    ssh: 'alice@gpu-rig.lan:22',
    remote: 'http://127.0.0.1:12580',
    ssh_host: 'gpu-rig.lan',
    ssh_port: 22,
    ssh_user: 'alice',
    ssh_auth: 'agent',
    endpoint: '127.0.0.1:12580',
    has_token: true,
    has_password: false,
    has_passphrase: false,
    has_proxy_password: false,
    projects: [],
    ...over,
});

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
// MUI appends " *" to a required field's label.
const field = (label: string) => screen.getByLabelText(new RegExp(`^${escape(label)}( \\*)?$`)) as HTMLInputElement;

function fillManual() {
    fireEvent.change(field('remoteHosts.dialog.host'), { target: { value: 'gpu-rig.lan' } });
    fireEvent.change(field('remoteHosts.dialog.username'), { target: { value: 'alice' } });
    fireEvent.change(field('remoteHosts.dialog.token'), { target: { value: 'tb-user-1' } });
}

it('sends the SOCKS5 proxy URL and its password with a new host', async () => {
    vi.mocked(remoteHostsApi.create).mockResolvedValue({ host: host() });
    render(<RemoteHostDialog open onClose={() => {}} onSaved={() => {}} />);
    await waitFor(() => expect(remoteHostsApi.sshConfig).toHaveBeenCalled());
    fillManual();

    const password = field('remoteHosts.dialog.proxyPassword');
    expect(password).toBeDisabled();
    fireEvent.change(field('remoteHosts.dialog.proxy'), { target: { value: ' socks5://bob@proxy.corp:1080 ' } });
    expect(password).not.toBeDisabled();
    fireEvent.change(password, { target: { value: 'pw' } });
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.dialog.save' }));

    await waitFor(() => expect(remoteHostsApi.create).toHaveBeenCalled());
    const body = vi.mocked(remoteHostsApi.create).mock.calls[0][0];
    expect(body.ssh.proxy_url).toBe('socks5://bob@proxy.corp:1080');
    expect(body.proxy_password).toBe('pw');
});

it('refuses a proxy that is not SOCKS5', async () => {
    render(<RemoteHostDialog open onClose={() => {}} onSaved={() => {}} />);
    await waitFor(() => expect(remoteHostsApi.sshConfig).toHaveBeenCalled());
    fillManual();
    fireEvent.change(field('remoteHosts.dialog.proxy'), { target: { value: 'http://proxy.corp:3128' } });
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.dialog.save' }));

    expect(await screen.findByText('remoteHosts.dialog.proxyScheme')).toBeInTheDocument();
    expect(remoteHostsApi.create).not.toHaveBeenCalled();
});

it('on edit shows the stored proxy, keeps its password when blank and clears the proxy when emptied', async () => {
    vi.mocked(remoteHostsApi.update).mockResolvedValue({ host: host() });
    const stored = host({ proxy_url: 'socks5://bob@proxy.corp:1080', has_proxy_password: true });
    render(<RemoteHostDialog open host={stored} onClose={() => {}} onSaved={() => {}} />);
    await waitFor(() => expect(remoteHostsApi.sshConfig).toHaveBeenCalled());

    expect(field('remoteHosts.dialog.proxy').value).toBe('socks5://bob@proxy.corp:1080');
    expect(field('remoteHosts.dialog.proxyPassword').placeholder).toBe('remoteHosts.dialog.keepSecret');
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.dialog.save' }));
    await waitFor(() => expect(remoteHostsApi.update).toHaveBeenCalledTimes(1));
    let body = vi.mocked(remoteHostsApi.update).mock.calls[0][1];
    expect(body.ssh.proxy_url).toBe('socks5://bob@proxy.corp:1080');
    expect(body.proxy_password).toBeUndefined();

    fireEvent.change(field('remoteHosts.dialog.proxy'), { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: 'remoteHosts.dialog.save' }));
    await waitFor(() => expect(remoteHostsApi.update).toHaveBeenCalledTimes(2));
    body = vi.mocked(remoteHostsApi.update).mock.calls[1][1];
    expect(body.ssh.proxy_url).toBeUndefined();
});

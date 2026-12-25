import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { listCredentials, revealCredential, rotateCredential, type Credential } from '@/services/credentialsApi';
import CredentialsKindPage from './CredentialsKindPage';

vi.mock('@/services/credentialsApi', () => ({ listCredentials: vi.fn(), revealCredential: vi.fn(), rotateCredential: vi.fn() }));
vi.mock('@/services/api', () => ({ api: { testWebTool: vi.fn(), checkMCPSource: vi.fn() } }));
const login = vi.fn();
vi.mock('@/contexts/AuthContext', () => ({ useAuth: () => ({ login }) }));
// The feature forms are their own pages' concern; only the target matters here.
vi.mock('./CredentialEditors', () => ({
    CredentialEditor: ({ target }: { target: unknown }) => (target ? <div data-testid="editor">{JSON.stringify(target)}</div> : null),
}));

const system: Credential[] = [
    { id: 'system:user_token', group: 'access', key: 'user_token', storage: 'config.json · user_token', status: 'set', hint: 'tb-user-…3f9a', revealable: true, rotatable: true },
    { id: 'system:model_token', group: 'access', key: 'model_token', storage: 'config.json · model_token', status: 'set', hint: 'tb-model-…9be2', revealable: true, rotatable: true },
    { id: 'signing:jwt_secret', group: 'signing', key: 'jwt_secret', storage: 'config.json · jwt_secret', status: 'set', revealable: false, rotatable: false },
];

const tools: Credential[] = [
    { id: 'webtool:SERPER_API_KEY', group: 'webtool', key: 'webtool_key', field: 'SERPER_API_KEY', ref: 'server-webtools', storage: 'env', status: 'set', hint: 'ser…0001', revealable: true, rotatable: false },
    { id: 'bot:b1:token', group: 'bot', key: 'bot_secret', label: 'ops', field: 'token', ref: 'b1', platform: 'telegram', storage: 'db', status: 'set', hint: '712…:AAF', revealable: true, rotatable: false },
];

const renderPage = (kind: 'system' | 'tools') => render(<MemoryRouter><CredentialsKindPage kind={kind} /></MemoryRouter>);

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listCredentials).mockImplementation(async (kind) => ({ success: true, data: kind === 'system' ? system : tools }));
});

describe('CredentialsKindPage', () => {
    it('lists masked hints only and reads no value until asked', async () => {
        renderPage('system');
        expect(await screen.findByText('tb-user-…3f9a')).toBeInTheDocument();
        expect(screen.getByText('Access tokens')).toBeInTheDocument();
        expect(screen.getByText('Signing secrets')).toBeInTheDocument();
        expect(screen.getByText('Hidden, never shown')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Reveal JWT secret/ })).toBeNull();
        expect(revealCredential).not.toHaveBeenCalled();
    });

    it('reveals only after the confirmation', async () => {
        vi.mocked(revealCredential).mockResolvedValue({ success: true, value: 'tb-user-full-value' });
        renderPage('system');
        fireEvent.click(await screen.findByRole('button', { name: 'Reveal User token' }));
        expect(revealCredential).not.toHaveBeenCalled();
        expect(screen.getByText(/recorded in the audit log/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Reveal' }));
        await waitFor(() => expect(revealCredential).toHaveBeenCalledWith('system:user_token'));
        expect(await screen.findByText('tb-user-full-value')).toBeInTheDocument();
    });

    it('cancelling the confirmation reveals nothing', async () => {
        renderPage('system');
        fireEvent.click(await screen.findByRole('button', { name: 'Reveal Model token' }));
        fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
        await waitFor(() => expect(screen.queryByText(/recorded in the audit log/)).toBeNull());
        expect(revealCredential).not.toHaveBeenCalled();
    });

    it('rotates after the confirmation and shows the new value once', async () => {
        vi.mocked(rotateCredential).mockResolvedValue({ success: true, value: 'tb-model-new' });
        renderPage('system');
        const rotateButtons = await screen.findAllByRole('button', { name: 'Rotate' });
        fireEvent.click(rotateButtons[1]);
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByText('Rotate Model token?')).toBeInTheDocument();
        expect(rotateCredential).not.toHaveBeenCalled();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Rotate' }));
        await waitFor(() => expect(rotateCredential).toHaveBeenCalledWith('system:model_token'));
        expect(await screen.findByText('tb-model-new')).toBeInTheDocument();
        expect(login).not.toHaveBeenCalled();
        expect(listCredentials).toHaveBeenCalledTimes(2);
    });

    it('a rotated user token signs this browser in with it', async () => {
        vi.mocked(rotateCredential).mockResolvedValue({ success: true, value: 'tb-user-new' });
        renderPage('system');
        fireEvent.click((await screen.findAllByRole('button', { name: 'Rotate' }))[0]);
        fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Rotate' }));
        await waitFor(() => expect(login).toHaveBeenCalledWith('tb-user-new'));
    });

    it('edits a tool key with its feature form', async () => {
        renderPage('tools');
        expect(await screen.findByText('Serper')).toBeInTheDocument();
        expect(screen.getByText('ops · Bot token')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Edit ops · Bot token' }));
        expect(screen.getByTestId('editor').textContent).toBe(JSON.stringify({ kind: 'bot', uuid: 'b1', platform: 'telegram' }));
        expect(screen.queryByRole('button', { name: 'Rotate' })).toBeNull();
    });

    it('shows one empty state when no tool has a key', async () => {
        vi.mocked(listCredentials).mockResolvedValue({ success: true, data: [] });
        renderPage('tools');
        expect(await screen.findByText('No tool credentials yet')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Set up web search' }));
        expect(screen.getByTestId('editor').textContent).toBe(JSON.stringify({ kind: 'webtool' }));
    });
});

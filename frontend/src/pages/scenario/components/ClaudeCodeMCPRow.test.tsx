import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useClaudeCodeMCP, ClaudeCodeMCPControl, ClaudeCodeMCPSettingsLink, type ClaudeCodeMCPState } from './ClaudeCodeMCPRow';

const getMCPConfig = vi.hoisted(() => vi.fn());
const setProfileMCPProfile = vi.hoisted(() => vi.fn());
const notifyError = vi.hoisted(() => vi.fn());
const navigate = vi.hoisted(() => vi.fn());

vi.mock('@/services/api', () => ({ api: { getMCPConfig, setProfileMCPProfile } }));
vi.mock('react-router-dom', () => ({ useNavigate: () => navigate }));
vi.mock('@/contexts/ProfileContext', () => ({
    useProfileContext: () => ({
        getProfiles: () => [{ id: 'p1', name: 'Profile one', mcp_profile: 'default' }],
        refresh: vi.fn(),
    }),
}));
vi.mock('@/features/mcp/profileStore', () => ({
    useMCPProfiles: () => [{ id: 'default', name: 'Default', tools: [] }],
}));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ error: notifyError }) }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key }),
}));

// Renders only the hook's data surface; the MCP dropdown itself is MUI and is
// exercised through the merged PluginFeatures panel there.
function Harness() {
    const state = useClaudeCodeMCP('claude_code', 'p1');
    return (
        <>
            <div data-testid="visible">{state.visible ? 'yes' : 'no'}</div>
            <div data-testid="label">{state.currentLabel}</div>
            <div data-testid="chip">{state.chipLabel}</div>
            <button onClick={() => state.choose('default')}>pick</button>
        </>
    );
}

beforeEach(() => {
    getMCPConfig.mockReset();
    setProfileMCPProfile.mockReset();
    notifyError.mockReset();
    navigate.mockReset();
});
afterEach(cleanup);

describe('useClaudeCodeMCP', () => {
    it('is visible and names the chosen profile once MCP is on, and saves a choice', async () => {
        getMCPConfig.mockResolvedValue({ success: true, enabled: true });
        setProfileMCPProfile.mockResolvedValue({ success: true });

        render(<Harness />);

        await waitFor(() => expect(screen.getByTestId('visible')).toHaveTextContent('yes'));
        expect(screen.getByTestId('label')).toHaveTextContent('Default MCP Server');
        // The chip uses the short name; the dropdown keeps the product name.
        expect(screen.getByTestId('chip')).toHaveTextContent('Default');

        fireEvent.click(screen.getByText('pick'));
        await waitFor(() =>
            expect(setProfileMCPProfile).toHaveBeenCalledWith('claude_code', 'p1', 'default'));
    });

    it('stays hidden while MCP is globally off', async () => {
        getMCPConfig.mockResolvedValue({ success: true, enabled: false });

        render(<Harness />);

        // Let the config settle; visibility stays false.
        await waitFor(() => expect(getMCPConfig).toHaveBeenCalled());
        expect(screen.getByTestId('visible')).toHaveTextContent('no');
    });
});

const mkState = (over: Partial<ClaudeCodeMCPState>): ClaudeCodeMCPState => ({
    visible: true,
    current: '',
    profiles: [] as ClaudeCodeMCPState['profiles'],
    missing: false,
    saving: false,
    currentLabel: 'None',
    chipLabel: 'None',
    choose: vi.fn(),
    ...over,
});

describe('ClaudeCodeMCPSettingsLink', () => {
    it('opens the MCP Tools page when no profile is chosen yet', () => {
        render(<ClaudeCodeMCPSettingsLink state={mkState({ current: '' })} />);
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.profile.mcpSettings' }));
        expect(navigate).toHaveBeenCalledWith('/mcp/tools');
    });

    it('opens the chosen profile page when one is set', () => {
        render(<ClaudeCodeMCPSettingsLink state={mkState({ current: 'default', currentLabel: 'Default MCP Server', chipLabel: 'Default' })} />);
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.profile.mcpOpen' }));
        expect(navigate).toHaveBeenCalledWith('/mcp/profile/default');
    });
});

describe('ClaudeCodeMCPControl picker', () => {
    it('lists the MCP profiles and saves the picked one', async () => {
        const choose = vi.fn();
        render(<ClaudeCodeMCPControl state={mkState({
            current: '',
            choose,
            profiles: [{ id: 'default', name: 'Default' }] as unknown as ClaudeCodeMCPState['profiles'],
        })} />);
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.profile.mcpLabel' }));
        fireEvent.click(await screen.findByText('Default MCP Server'));
        expect(choose).toHaveBeenCalledWith('default');
    });
});

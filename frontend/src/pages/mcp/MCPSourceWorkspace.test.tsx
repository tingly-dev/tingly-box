import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import MCPSourceWorkspace from './MCPSourceWorkspace';
import type { MCPRouteSource, MCPSourceConfig } from '../../features/mcp/types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_: string, o: { defaultValue: string }) => o.defaultValue }),
}));
const save = vi.fn();
const source: MCPSourceConfig = {
    id: 'docs',
    name: 'Docs',
    transport: 'http',
    enabled: true,
    tool_policies: { read: { enabled: true }, other: { enabled: false } },
};
const route: MCPRouteSource = {
    id: 'docs',
    name: 'Docs',
    origin: 'external',
    transport: 'http',
    state: 'connected',
    address: 'https://docs.test/mcp',
    processing: 'standard',
    tools: [
        {
            source_id: 'docs',
            name: 'read',
            normalized_name: 'tingly_box_mcp__docs__read',
            enabled: true,
            implementation: 'mcp',
            usage: { client: true, gateway: false },
            input_schema: {},
        },
    ],
};
const open = (s = source, r = route) =>
    render(
        <MCPSourceWorkspace
            source={s}
            route={r}
            saveSource={save}
            onDelete={vi.fn()}
            onRefresh={vi.fn()}
        />
    );

describe('configuration workspace', () => {
    it('edits configuration only and leaves enablement switches to the card', () => {
        open();
        expect(screen.getByRole('button', { name: 'Connection settings' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Remove connection' })).toBeInTheDocument();
        expect(screen.getByText(/edits configuration only/i)).toBeInTheDocument();
        expect(screen.queryAllByRole('switch')).toHaveLength(0);
    });
    it('keeps the built-in Advisor without a remove action or enablement switch', () => {
        const advisor = { ...source, id: 'advisor', origin: 'builtin', transport: 'inprocess' };
        open(advisor, { ...route, id: 'advisor' });
        expect(screen.queryByText(/Consultation model/)).toBeNull();
        expect(screen.queryByRole('button', { name: 'Connection settings' })).toBeNull();
        expect(screen.getByText('Runs inside Tingly Box.')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Remove connection' })).toBeNull();
        expect(screen.queryAllByRole('switch')).toHaveLength(0);
    });
    it('offers a retry when the connection is not established', () => {
        open(source, { ...route, state: 'error' });
        expect(screen.getByText(/Connection failed/i)).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Retry connection' })).toBeInTheDocument();
    });
});

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import ModelRequestHeader from '@/features/routing/ModelRequestHeader';
import UnifiedRoutingGraph from '@/features/routing/UnifiedRoutingGraph';
import type { ConfigRecord } from '@/features/routing/RoutingGraphTypes';
import { flagsToApi } from './flagHelpers';

const openChip = () => fireEvent.click(screen.getByRole('button', { name: /^Limits:/ }));

describe('shared limits chip', () => {
    it('opens the existing rule setting and saves a preset without toggling the card', () => {
        const onChange = vi.fn();
        const onClick = vi.fn();
        render(<ModelRequestHeader modelName="tingly/cc" limits={[{ kind: 'maxOutput', value: 0, onChange }]} onClick={onClick} />);
        expect(screen.getByText('Limits: Auto')).toBeVisible();
        openChip();
        fireEvent.click(screen.getByRole('button', { name: '256K' }));
        expect(screen.getByRole('textbox')).toHaveValue('256000');
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(onChange).toHaveBeenCalledExactlyOnceWith(256000);
        expect(onClick).not.toHaveBeenCalled();
    });

    it('validates custom integers and resets to Auto without setting a default cap', () => {
        const onChange = vi.fn();
        render(<ModelRequestHeader modelName="tingly/cc" limits={[{ kind: 'maxOutput', value: 128000, onChange }]} />);
        openChip();
        const input = screen.getByRole('textbox');
        expect(input).toHaveValue('128000');
        for (const value of ['0', '-1', '1.5', '1000001', '1e5', '']) {
            fireEvent.change(input, { target: { value } });
            expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
        }
        fireEvent.click(screen.getByRole('button', { name: 'Use Auto' }));
        expect(onChange).toHaveBeenCalledExactlyOnceWith(0);
    });

    it('writes the same flag for Claude Code profiles while preserving other flags', () => {
        const record: ConfigRecord = {
            uuid: 'r', scenario: 'claude_code:p1', requestModel: 'tingly/cc',
            responseModel: '', active: true, providers: [], flags: { context1m: true, maxOutputTokens: 64000 },
        };
        const onUpdateRecord = vi.fn();
        const { rerender } = render(<UnifiedRoutingGraph record={record} providers={[]} onUpdateRecord={onUpdateRecord} />);
        openChip();
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '123456' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(onUpdateRecord).toHaveBeenCalledExactlyOnceWith('flags', { context1m: true, maxOutputTokens: 123456 });
        expect(flagsToApi(onUpdateRecord.mock.calls[0][1])).toEqual({ context_1m: true, max_output_tokens: 123456 });
        rerender(<UnifiedRoutingGraph record={{...record, scenario: 'codex'}} providers={[]} onUpdateRecord={onUpdateRecord} />);
        expect(screen.getByRole('button', { name: 'Limits: Auto' })).toBeVisible();
        openChip();
        expect(screen.getByRole('slider', { name: 'Auto-compact trigger' })).toBeVisible();
        expect(screen.queryByRole('textbox', { name: 'Max output tokens' })).toBeNull();
    });
});

it('renders both editors in a single capsule when both fields are configured', () => {
    const onOutput = vi.fn();
    const onCompact = vi.fn();
    render(<ModelRequestHeader modelName="combined" limits={[
        { kind: 'maxOutput', value: 128000, onChange: onOutput },
        { kind: 'compact', value: 75, context1M: false, onChange: onCompact },
    ]} />);
    expect(screen.getAllByRole('button', { name: /^Limits:/ })).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Limits: 128K · 75%' })).toBeVisible();
    openChip();
    expect(screen.getByRole('textbox', { name: 'Max output tokens' })).toBeVisible();
    expect(screen.getByRole('slider', { name: 'Auto-compact trigger' })).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: '256K' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onOutput).toHaveBeenCalledExactlyOnceWith(256000);
    // Saving one field does not close the combined editor or change the other.
    expect(screen.getByRole('slider', { name: 'Auto-compact trigger' })).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: /^Use Apply Config value/ }));
    expect(onCompact).toHaveBeenCalledExactlyOnceWith(0);
});

it('does not show a limits capsule in a scenario that supplies no fields', () => {
    const record: ConfigRecord = {
        uuid: 'r', scenario: 'openai', requestModel: 'm', responseModel: '', active: true, providers: [],
    };
    render(<UnifiedRoutingGraph record={record} providers={[]} onUpdateRecord={vi.fn()} />);
    expect(screen.queryByRole('button', { name: /^Limits:/ })).toBeNull();
});

it('keeps the Codex per-rule slider save when closing the shared popover', async () => {
    const record: ConfigRecord = {
        uuid: 'codex-r', scenario: 'codex', requestModel: 'gpt-5', responseModel: '',
        active: true, providers: [], flags: { context1m: true, codexCompactPercent: 75 },
    };
    const onUpdateRecord = vi.fn();
    render(<UnifiedRoutingGraph record={record} providers={[]} onUpdateRecord={onUpdateRecord} />);
    expect(screen.getByRole('button', { name: 'Limits: 75%' })).toBeVisible();
    openChip();
    const slider = screen.getByRole('slider', { name: 'Auto-compact trigger' });
    fireEvent.change(slider, { target: { value: '76' } });
    fireEvent.keyDown(slider, { key: 'Escape' });
    await waitFor(() => expect(onUpdateRecord).toHaveBeenCalledExactlyOnceWith('flags', {
        context1m: true, codexCompactPercent: 76,
    }));
});

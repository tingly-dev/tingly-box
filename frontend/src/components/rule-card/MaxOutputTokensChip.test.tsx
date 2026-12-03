import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import ModelRequestHeader from '@/components/ModelRequestHeader';
import UnifiedRoutingGraph from '@/components/UnifiedRoutingGraph';
import type { ConfigRecord } from '@/components/RoutingGraphTypes';
import { flagsToApi } from './flagHelpers';

const openChip = () => fireEvent.click(screen.getByRole('button', { name: /^Max output tokens:/ }));

describe('Claude Code max output tokens chip', () => {
    it('opens the existing rule setting and saves a preset without toggling the card', () => {
        const onChange = vi.fn();
        const onClick = vi.fn();
        render(<ModelRequestHeader modelName="tingly/cc" onMaxOutputTokensChange={onChange} onClick={onClick} />);
        expect(screen.getByText('Max output: Auto')).toBeVisible();
        openChip();
        fireEvent.click(screen.getByRole('button', { name: '256K' }));
        expect(screen.getByRole('textbox')).toHaveValue('256000');
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(onChange).toHaveBeenCalledExactlyOnceWith(256000);
        expect(onClick).not.toHaveBeenCalled();
    });

    it('validates custom integers and resets to Auto without setting a default cap', () => {
        const onChange = vi.fn();
        render(<ModelRequestHeader modelName="tingly/cc" maxOutputTokens={128000} onMaxOutputTokensChange={onChange} />);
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
        expect(screen.queryByRole('button', { name: /^Max output tokens:/ })).toBeNull();
    });
});

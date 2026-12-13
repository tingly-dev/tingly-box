import { describe, expect, it } from 'vitest';
import type { Provider } from '@/types/provider';
import { nativeFormats, outputIssue } from './ImageOutputControls';

const direct = { provider: 'p', model: 'gpt-image-2.6-sunburst' };
const provider = { uuid: 'p', enabled: true, api_style: 'openai' } as Provider;

describe('native output routing', () => {
    it('distinguishes Codex from GPT Image even behind aliases', () => {
        expect(nativeFormats(direct, [provider])).toEqual(['gif', 'svg']);
        const codex = { ...provider, auth_type: 'oauth', oauth_detail: { issuer: 'codex' } } as Provider;
        expect(nativeFormats({ ...direct, model: 'gpt-5' }, [codex])).toEqual(['gif']);
    });
    it('leaves ambiguous and other provider routes alone', () => {
        expect(nativeFormats(null, [provider])).toEqual([]);
        expect(nativeFormats(direct, [])).toEqual([]);
        expect(nativeFormats(direct, [{ ...provider, api_style: 'google' }])).toEqual([]);
        expect(nativeFormats({ ...direct, model: 'dall-e-3' }, [provider])).toEqual([]);
    });
    it('blocks invalid frame limits, masks and unsupported restored settings, without changing default requests', () => {
        const gif = { format: 'gif' as const, frames: 9, durationMs: 200 };
        expect(outputIssue(undefined, [], true)).toBeUndefined();
        expect(outputIssue(gif, ['gif'], false)).toBeUndefined();
        expect(outputIssue(gif, ['gif'], true)).toBe('playground.gifMask');
        expect(outputIssue({ format: 'svg' }, ['gif'], false)).toBe('playground.unsupportedOutput');
        for (const frames of [1, 3.5, 17]) {
            expect(outputIssue({ ...gif, frames }, ['gif'], false)).toBe('playground.gifLimits');
        }
        for (const durationMs of [19, 2001]) {
            expect(outputIssue({ ...gif, durationMs }, ['gif'], false)).toBe('playground.gifLimits');
        }
    });
});

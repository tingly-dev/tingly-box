import { describe, expect, it } from 'vitest';
import { keepTailChars } from './TailText';

describe('keepTailChars', () => {
    it('keeps a value that fits the budget untouched', () => {
        expect(keepTailChars('sonnet', 6)).toBe('sonnet');
        expect(keepTailChars('sonnet', 40)).toBe('sonnet');
    });

    it('keeps the last budget-1 characters, led by one ellipsis', () => {
        expect(keepTailChars('accounts/fireworks/models/deepseek-v4p1-flash-1017', 30))
            .toBe('…dels/deepseek-v4p1-flash-1017');
        expect(keepTailChars('a/b/c', 4)).toBe('…b/c');
    });

    it('applies one length rule to any name, with no separator parsing', () => {
        expect(keepTailChars('claude-sonnet-4-5-20250929', 18)).toBe('…nnet-4-5-20250929');
        expect(keepTailChars('Fireworks 生产账号（团队共享）', 8)).toBe('…号（团队共享）');
    });

    it('never grows a value and never returns a string longer than the budget', () => {
        const value = 'gpt-5.1-codex-max-2026-01-15';
        for (const budget of [1, 2, 5, 14, 30]) {
            expect(keepTailChars(value, budget).length).toBeLessThanOrEqual(Math.max(budget, 1));
        }
    });
});

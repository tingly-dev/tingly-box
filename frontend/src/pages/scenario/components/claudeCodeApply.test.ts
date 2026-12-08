import type { TFunction } from 'i18next';
import { beforeEach, expect, test, vi } from 'vitest';

const { applyClaudeConfig, getAppliedClaudeConfig } = vi.hoisted(() => ({
    applyClaudeConfig: vi.fn(),
    getAppliedClaudeConfig: vi.fn(),
}));
vi.mock('@/services/api', () => ({ api: { applyClaudeConfig, getAppliedClaudeConfig } }));

import { applyContext1M, reapplyClaudeConfig } from './claudeCodeApply';

const t = ((key: string) => key) as unknown as TFunction;

const rules = [
    { uuid: 'builtin:claude_code:cc', request_model: 'cc', active: true, flags: { context_1m: true } },
    { uuid: 'builtin:claude_code:haiku', request_model: 'fast-route', active: true, flags: {} },
];

const appliedPrefs = {
    ANTHROPIC_DEFAULT_HAIKU_MODEL: 'fast-route',
    CLAUDE_CODE_MAX_OUTPUT_TOKENS: '64000',
    CLAUDE_CODE_AUTO_COMPACT_WINDOW: '1000000',
    MY_SETTING: 'x',
};

beforeEach(() => {
    applyClaudeConfig.mockReset().mockResolvedValue({ success: true });
    getAppliedClaudeConfig.mockReset().mockResolvedValue({
        success: true,
        exists: true,
        preferences: appliedPrefs,
        defaultMode: 'plan',
        installStatusLine: true,
        showThinkingSummaries: false,
    });
});

const sentPrefs = () => applyClaudeConfig.mock.calls[0][0];

test('turning 1M off drops the suffix even though the rule still says context_1m', async () => {
    await applyContext1M(t, { rules, slots: ['haiku'] }, { enabled: false, ruleUuid: 'builtin:claude_code:cc' });

    expect(sentPrefs().ANTHROPIC_DEFAULT_OPUS_MODEL).toBe('cc');
    expect(sentPrefs().CLAUDE_CODE_AUTO_COMPACT_WINDOW).toBe('200000');
});

test('the 1M re-apply keeps a split slot and its renamed rule', async () => {
    await applyContext1M(t, { rules, slots: ['haiku'] }, { enabled: true, ruleUuid: 'builtin:claude_code:cc' });

    expect(sentPrefs().ANTHROPIC_DEFAULT_HAIKU_MODEL).toBe('fast-route');
    expect(sentPrefs().ANTHROPIC_DEFAULT_OPUS_MODEL).toBe('cc[1m]');
});

test('one-click apply keeps what the user applied before', async () => {
    await reapplyClaudeConfig(t, { rules, slots: [] });

    const [prefs, installStatusLine, defaultMode, showThinkingSummaries] = applyClaudeConfig.mock.calls[0];
    expect(prefs.CLAUDE_CODE_MAX_OUTPUT_TOKENS).toBe('64000');
    expect(prefs.MY_SETTING).toBe('x');
    expect(installStatusLine).toBe(true);
    expect(defaultMode).toBe('plan');
    expect(showThinkingSummaries).toBe(false);
});

test('one-click apply with nothing applied yet writes the rule-derived defaults', async () => {
    getAppliedClaudeConfig.mockResolvedValue({ success: true, exists: false });

    await reapplyClaudeConfig(t, { rules, slots: [] }, { installStatusLine: true });

    const [prefs, installStatusLine] = applyClaudeConfig.mock.calls[0];
    expect(prefs.ANTHROPIC_DEFAULT_HAIKU_MODEL).toBe('cc[1m]');
    expect(prefs.CLAUDE_CODE_MAX_OUTPUT_TOKENS).toBe('32000');
    expect(installStatusLine).toBe(true);
});

test('a 1M toggle with nothing applied updates nothing', async () => {
    getAppliedClaudeConfig.mockResolvedValue({ success: true, exists: false });

    const result = await applyContext1M(t, { rules }, { enabled: true });

    expect(result.success).toBe(false);
    expect(applyClaudeConfig).not.toHaveBeenCalled();
});

import type { TFunction } from 'i18next';
import { beforeEach, expect, test, vi } from 'vitest';

const { reapplyClaudeConfig: reapplyApi, getAppliedClaudeConfig } = vi.hoisted(() => ({
    reapplyClaudeConfig: vi.fn(),
    getAppliedClaudeConfig: vi.fn(),
}));
vi.mock('@/services/api', () => ({ api: { reapplyClaudeConfig: reapplyApi, getAppliedClaudeConfig } }));

import { applyContext1M, reapplyClaudeConfig, reapplyIfApplied } from './claudeCodeApply';

const t = ((key: string) => key) as unknown as TFunction;

const ctx = { rules: [{ uuid: 'builtin:claude_code:cc', request_model: 'stale', flags: { context_1m: true } }] };

beforeEach(() => {
    reapplyApi.mockReset().mockResolvedValue({ success: true, createdFiles: [], updatedFiles: ['~/.claude/settings.json'] });
    getAppliedClaudeConfig.mockReset().mockResolvedValue({ success: true, exists: true });
});

// The backend re-applies the file with the rules' slots (internal/server
// configapply_harness_test.go "one-click re-apply ..."): the page sends no
// values of its own, so stale rules on the page cannot reach the file.
test('one-click apply asks the backend to re-apply, sending no preferences', async () => {
    const result = await reapplyClaudeConfig(t, ctx);

    expect(reapplyApi).toHaveBeenCalledExactlyOnceWith(undefined);
    expect(result).toMatchObject({ success: true, files: ['~/.claude/settings.json'] });
});

test('apply with the status line asks for it', async () => {
    await reapplyClaudeConfig(t, ctx, { installStatusLine: true });

    expect(reapplyApi).toHaveBeenCalledExactlyOnceWith(true);
});

test('a 1M toggle re-applies through the backend', async () => {
    await applyContext1M(t, ctx, { enabled: false, ruleUuid: 'builtin:claude_code:cc' });

    expect(reapplyApi).toHaveBeenCalledOnce();
});

test('a 1M toggle with nothing applied updates nothing', async () => {
    getAppliedClaudeConfig.mockResolvedValue({ success: true, exists: false });

    const result = await applyContext1M(t, ctx, { enabled: true });

    expect(result.success).toBe(false);
    expect(reapplyApi).not.toHaveBeenCalled();
});

// A rename re-applies so settings.json names the rule as it is called now
// (internal/toolconfig/cc_rename_test.go: stale names still route by UUID).
test('a slot rule rename re-applies through the backend', async () => {
    await reapplyIfApplied(t, ctx);

    expect(reapplyApi).toHaveBeenCalledOnce();
});

test('a slot rule rename with nothing applied updates nothing', async () => {
    getAppliedClaudeConfig.mockResolvedValue({ success: true, exists: false });

    expect((await reapplyIfApplied(t, ctx)).success).toBe(false);
    expect(reapplyApi).not.toHaveBeenCalled();
});

test('a failed re-apply reports the backend message', async () => {
    reapplyApi.mockResolvedValue({ success: false, message: 'disk full' });

    expect(await reapplyClaudeConfig(t, ctx)).toEqual({ success: false, error: 'disk full' });
});

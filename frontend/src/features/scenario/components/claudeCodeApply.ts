import type { TFunction } from 'i18next';
import { api } from '@/services/api';
import type { AgentApplyContext } from '@/features/scenario/AgentPage';
import type { AgentApplyResult } from './agentSetup';
import type { ClaudeCodeDefaultMode } from './ClaudeCodeQuickConfig';

// Normalize the backend's ApplyConfigResponse into AgentApplyResult. The
// richer fields (created/updated/backup) let the dialog show a detailed
// alert while the Quick Start card keeps using the flat `files` list.
export const applyClaudeConfig = async (
    t: TFunction,
    prefs: Record<string, string>,
    installStatusLine: boolean,
    defaultMode: ClaudeCodeDefaultMode = 'auto',
    showThinkingSummaries: boolean = true,
    coAuthoredBy?: boolean,
    skipWebFetchPreflight?: boolean,
): Promise<AgentApplyResult> => {
    try {
        return applyResult(t, await api.applyClaudeConfig(prefs, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight));
    } catch (e: any) {
        return { success: false, error: e?.message || t('claudeCode.applyFailed') };
    }
};

const applyResult = (t: TFunction, result: any): AgentApplyResult => {
    if (result?.success) {
        const created = result.createdFiles || [];
        const updated = result.updatedFiles || [];
        return {
            success: true,
            files: [...created, ...updated],
            createdFiles: created,
            updatedFiles: updated,
            backupPaths: result.backupPaths || [],
        };
    }
    return { success: false, error: result?.message || t('agentSetup.apply.failed') };
};

// A re-apply from the page (one-click Apply, a rule's 1M toggle): the backend
// re-applies what the user applied (their tuning values, mode, thinking
// summaries, status line) with the model slots and window the rules give now,
// or tb's defaults when nothing is applied yet; the page sends no values of
// its own. `onlyIfApplied` (the 1M toggle): nothing applied, nothing to update.
export const reapplyClaudeConfig = async (
    t: TFunction,
    _ctx?: AgentApplyContext,
    { installStatusLine, onlyIfApplied = false }: { installStatusLine?: boolean; onlyIfApplied?: boolean } = {},
): Promise<AgentApplyResult> => {
    try {
        if (onlyIfApplied) {
            const applied = await api.getAppliedClaudeConfig();
            if (!applied?.success) return { success: false, error: applied?.error || t('agentSetup.apply.failed') };
            if (!applied.exists) return { success: false };
        }
        return applyResult(t, await api.reapplyClaudeConfig(installStatusLine));
    } catch (e: any) {
        return { success: false, error: e?.message || t('claudeCode.applyFailed') };
    }
};

// A rule saved with a change the settings file carries (a rename, the 1M
// toggle) re-applies, so the file names and sizes the rules as they are now;
// nothing applied, nothing to update.
export const reapplyIfApplied = (
    t: TFunction,
    ctx: AgentApplyContext,
): Promise<AgentApplyResult> => reapplyClaudeConfig(t, ctx, { onlyIfApplied: true });

// A rule's 1M toggle re-applies once the rule is saved (the rule card waits
// for the save), so the backend reads the toggled flag from the rule.
export const applyContext1M = (
    t: TFunction,
    ctx: AgentApplyContext,
    _change: { enabled: boolean; ruleUuid?: string },
): Promise<AgentApplyResult> => reapplyIfApplied(t, ctx);

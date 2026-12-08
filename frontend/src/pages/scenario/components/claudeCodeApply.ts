import type { TFunction } from 'i18next';
import { api } from '@/services/api';
import type { AgentApplyContext } from '../AgentPage';
import type { AgentApplyResult } from './agentSetup';
import { type ClaudeCodeDefaultMode, derivePrefsFromRules } from './ClaudeCodeQuickConfig';
import { restoreAppliedClaudeCodePrefs } from './claudeCodePrefsState';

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
        const result = await api.applyClaudeConfig(prefs, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight);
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
    } catch (e: any) {
        return { success: false, error: e?.message || t('claudeCode.applyFailed') };
    }
};

// A re-apply from the page (one-click Apply, a rule's 1M toggle) writes the
// model slots the rules give now over what the user already applied: their
// tuning values, mode, thinking summaries and status line stay. Without an
// applied config it writes the rule-derived defaults, unless `onlyIfApplied`
// (the 1M toggle: nothing applied means nothing to update).
export const reapplyClaudeConfig = async (
    t: TFunction,
    { rules, slots }: AgentApplyContext,
    { installStatusLine, onlyIfApplied = false }: { installStatusLine?: boolean; onlyIfApplied?: boolean } = {},
): Promise<AgentApplyResult> => {
    try {
        const applied = await api.getAppliedClaudeConfig();
        if (!applied?.success) return { success: false, error: applied?.error || t('agentSetup.apply.failed') };
        const generated = derivePrefsFromRules({ rules, slots });
        if (!applied.exists) {
            if (onlyIfApplied) return { success: false };
            return await applyClaudeConfig(t, generated as Record<string, string>, !!installStatusLine);
        }
        const prefs = restoreAppliedClaudeCodePrefs({ generated, applied: applied.preferences || {} });
        return await applyClaudeConfig(
            t,
            prefs as Record<string, string>,
            installStatusLine ?? !!applied.installStatusLine,
            (applied.defaultMode || 'auto') as ClaudeCodeDefaultMode,
            applied.showThinkingSummaries ?? undefined,
        );
    } catch (e: any) {
        return { success: false, error: e?.message || t('claudeCode.applyFailed') };
    }
};

// A rule's 1M toggle re-applies with the toggled flag overlaid: it may not
// have reached `rules` yet. Both spellings are set, since derivePrefsFromRules
// reads either and the API's is context_1m.
export const applyContext1M = (
    t: TFunction,
    ctx: AgentApplyContext,
    change: { enabled: boolean; ruleUuid?: string },
): Promise<AgentApplyResult> => reapplyClaudeConfig(t, {
    ...ctx,
    rules: ctx.rules.map(rule =>
        change.ruleUuid && rule.uuid !== change.ruleUuid
            ? rule
            : { ...rule, flags: { ...rule.flags, context_1m: change.enabled, context1m: change.enabled } }),
}, { onlyIfApplied: true });

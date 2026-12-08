import type { ClaudeCodePrefs } from './ClaudeCodeQuickConfig';

const MODEL_SLOT_KEYS = [
    'ANTHROPIC_MODEL',
    'ANTHROPIC_DEFAULT_HAIKU_MODEL',
    'ANTHROPIC_DEFAULT_SONNET_MODEL',
    'ANTHROPIC_DEFAULT_OPUS_MODEL',
    'ANTHROPIC_DEFAULT_FABLE_MODEL',
    'CLAUDE_CODE_SUBAGENT_MODEL',
] as const satisfies readonly (keyof ClaudeCodePrefs)[];

const COMPACT_WINDOW_DEFAULTS = ['200000', '1000000'];

interface RestoreAppliedPrefsInput {
    generated: ClaudeCodePrefs;
    applied?: ClaudeCodePrefs;
}

// Applied settings persist user-tunable values, but model slots are routing
// artifacts and always come from the current mode's well-known rule UUIDs.
// This prevents stale model strings from masking a renamed request_model.
export const restoreAppliedClaudeCodePrefs = ({
    generated,
    applied = {},
}: RestoreAppliedPrefsInput): ClaudeCodePrefs => {
    const restored: ClaudeCodePrefs = { ...generated, ...applied };
    for (const key of MODEL_SLOT_KEYS) {
        const generatedValue = generated[key];
        if (generatedValue === undefined) {
            delete restored[key];
        } else {
            restored[key] = generatedValue;
        }
    }
    // The compact window follows the rules' 1M flag while it holds one of tb's
    // two defaults (the backend's followContext1MWindow); a window the user
    // picked is kept.
    const window = applied.CLAUDE_CODE_AUTO_COMPACT_WINDOW;
    if (window === undefined || COMPACT_WINDOW_DEFAULTS.includes(window)) {
        restored.CLAUDE_CODE_AUTO_COMPACT_WINDOW = generated.CLAUDE_CODE_AUTO_COMPACT_WINDOW;
    }
    return restored;
};

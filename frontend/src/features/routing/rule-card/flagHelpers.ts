import type { FlagSpec, RuleFlags, RuleFlagsApi, VisionProxyServiceRef } from '@/features/routing/RoutingGraphTypes';
import type { Translate } from '@tingly/ui/utils/translate';

// FLAG_I18N_KEYS maps a registry key to its translated label/description. The
// backend registry is the single source of the flag list, but its copy is
// English-only; flags listed here render localized copy instead, falling back
// to the backend text for any locale that lacks a key.
const FLAG_I18N_KEYS: Record<string, { label: string; description: string }> = {
    grok_cli_version: {
        label: 'flags.grokCliVersion.label',
        description: 'flags.grokCliVersion.description',
    },
    max_output_tokens: {
        label: 'flags.maxOutputTokens.label',
        description: 'flags.maxOutputTokens.description',
    },
    web_tool: {
        label: 'flags.webTool.label',
        description: 'flags.webTool.description',
    },
};

/** localizeFlagSpec replaces a registry spec's English label/description with
 * translated copy when the app ships keys for that flag key. */
export function localizeFlagSpec<T extends FlagSpec>(
    spec: T,
    t: Translate,
): T {
    const keys = FLAG_I18N_KEYS[spec.key];
    if (!keys) return spec;
    return {
        ...spec,
        label: t(keys.label, { defaultValue: spec.label }),
        description: t(keys.description, { defaultValue: spec.description }),
    };
}

export function snakeToCamel(s: string): string {
    return s.replace(/_([a-z0-9])/g, (_, c) => c.toUpperCase());
}

export function camelToSnake(s: string): string {
    // First handle the special case of digits at the end (e.g., context1m -> context_1m)
    let result = s.replace(/([a-z])([0-9])([a-z])/g, '$1_$2$3');
    // Then handle regular camelCase to snake_case (only uppercase letters)
    result = result.replace(/([a-z])([A-Z])/g, '$1_$2').toLowerCase();
    return result;
}

export function getFlagValue(flags: RuleFlags | undefined, key: string): unknown {
    if (!flags) return undefined;
    return (flags as Record<string, unknown>)[snakeToCamel(key)];
}

// Typed readers over a flag value — thin views of getFlagValue used by the
// catalog dialog's per-type editors.
export const flagToBool = (flags: RuleFlags | undefined, key: string): boolean =>
    !!getFlagValue(flags, key);

export const flagToInt = (flags: RuleFlags | undefined, key: string): number =>
    (getFlagValue(flags, key) as number) ?? 0;

export const flagToString = (flags: RuleFlags | undefined, key: string): string =>
    (getFlagValue(flags, key) as string) ?? '';

export const flagToServiceRef = (flags: RuleFlags | undefined, key: string): VisionProxyServiceRef | undefined =>
    getFlagValue(flags, key) as VisionProxyServiceRef | undefined;

export function setFlagValue(flags: RuleFlags, key: string, value: unknown): RuleFlags {
    return { ...flags, [snakeToCamel(key)]: value };
}

export function flagDefault(spec: FlagSpec): unknown {
    switch (spec.type) {
        case 'bool': return false;
        case 'string': return '';
        case 'int': return 0;
        case 'enum': return spec.options?.[0]?.value ?? '';
        case 'service_ref': return undefined;
        case 'headers': return undefined;
        case 'multi_enum': return '';
    }
}

export function enumInactive(spec: FlagSpec): string {
    return spec.options?.[0]?.value ?? '';
}

export function isFlagActive(spec: FlagSpec, flags: RuleFlags): boolean {
    const value = getFlagValue(flags, spec.key);
    switch (spec.type) {
        case 'bool': return !!value;
        case 'string': return typeof value === 'string' && value !== '';
        case 'int': return typeof value === 'number' && value > 0;
        case 'enum': {
            const inactive = enumInactive(spec);
            return value !== '' && value !== undefined && value !== inactive;
        }
        case 'service_ref': {
            const ref = value as VisionProxyServiceRef | undefined;
            return !!(ref && ref.provider && ref.model);
        }
        case 'headers': {
            const map = value as Record<string, string> | undefined;
            return !!map && Object.keys(map).length > 0;
        }
        case 'multi_enum': return typeof value === 'string' && value !== '';
        default: return false;
    }
}

// Collapse enum inactive sentinel to '' for omitempty on the wire.
export function normalizeEnumForStorage(spec: FlagSpec, value: string): string {
    const inactive = enumInactive(spec);
    return (inactive !== '' && value === inactive) ? '' : value;
}

export function apiToFlags(api: RuleFlagsApi | undefined): RuleFlags {
    if (!api) return {};
    const flags: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(api)) {
        flags[snakeToCamel(key)] = value;
    }
    return flags as RuleFlags;
}

export function flagsToApi(flags: RuleFlags | undefined): RuleFlagsApi {
    if (!flags) return {};
    const api: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(flags)) {
        api[camelToSnake(key)] = value;
    }
    return api as RuleFlagsApi;
}

// headersValue reads a headers-type flag as a name→value map (empty when unset).
export function headersValue(flags: RuleFlags | undefined, key: string): Record<string, string> {
    return (getFlagValue(flags, key) as Record<string, string> | undefined) ?? {};
}

// multiEnumValues reads a multi_enum flag as the array of selected option
// values (comma-separated string on the wire; empty array when unset).
export function multiEnumValues(flags: RuleFlags | undefined, key: string): string[] {
    const raw = getFlagValue(flags, key);
    if (typeof raw !== 'string' || raw === '') return [];
    return raw.split(',').map((s) => s.trim()).filter(Boolean);
}

// toggleMultiEnumValue flips one option inside a multi_enum selection and
// returns the new comma-separated storage value ('' when nothing selected).
export function toggleMultiEnumValue(current: string | undefined, option: string): string {
    const values = (current ?? '').split(',').map((s) => s.trim()).filter(Boolean);
    const idx = values.indexOf(option);
    if (idx >= 0) values.splice(idx, 1);
    else values.push(option);
    return values.join(',');
}

// THINKING_LADDER mirrors thinking.Ladder on the server: the levels it can
// order. Custom thinking levels are never clamped to or from.
const THINKING_LADDER = ['off', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

// thinkingEffortOptionAllowed reports whether a thinking_effort option is sent
// unchanged under the rule's own thinking_levels set. "By Client" ('') always
// is; with no set, or a set of only custom levels, every level is; "off" is
// when the set allows off or OpenAI's none.
export function thinkingEffortOptionAllowed(flags: RuleFlags | undefined, value: string): boolean {
    if (value === '') return true;
    const levels = multiEnumValues(flags, 'thinking_levels').filter((l) => THINKING_LADDER.includes(l));
    if (levels.length === 0) return true;
    if (value === 'off') return levels.includes('off') || levels.includes('none');
    return levels.includes(value);
}

// customMultiEnumValues are the selected values of a multi_enum flag that are
// not among the spec's options (typed in when the spec allows custom values).
export function customMultiEnumValues(flags: RuleFlags | undefined, spec: FlagSpec): string[] {
    const known = new Set((spec.options || []).map((o) => o.value));
    return multiEnumValues(flags, spec.key).filter((v) => !known.has(v));
}

// withCustomMultiEnumValues replaces the custom part of a multi_enum value with
// the comma-separated text typed in, keeping the checked options. A typed
// value that is one of the options checks it instead of being dropped.
export function withCustomMultiEnumValues(flags: RuleFlags | undefined, spec: FlagSpec, text: string): string {
    const known = new Set((spec.options || []).map((o) => o.value));
    const checked = multiEnumValues(flags, spec.key).filter((v) => known.has(v));
    const typed = text.split(',').map((s) => s.trim().toLowerCase()).filter((s) => s !== '');
    return [...new Set([...checked, ...typed])].join(',');
}

import { v4 as uuidv4 } from 'uuid';
import { api } from '@/services/api';
import type { SmartRouting, ConfigProvider, Rule, ConfigRecord, RuleFlags, RuleFlagsApi, FlagSpec } from '@/features/routing/RoutingGraphTypes';
import { getFlagValue, flagDefault, isFlagActive, snakeToCamel, apiToFlags } from './flagHelpers';
import { downloadText } from '@/utils/download';
import { writeToClipboard } from '@tingly/ui/utils/clipboard';

// ============================================================================
// Helper Functions
// ============================================================================

/**
 * Checks if a model name is a wildcard that matches any model
 */
export function isWildcardModelName(modelName: string): boolean {
    return modelName === '*';
}

// ============================================================================
// Converter Functions
// ============================================================================

/**
 * Converts a service from Rule format to ConfigProvider format
 */
function serviceToConfigProvider(service: any): ConfigProvider {
    return {
        uuid: service.id || service.uuid || uuidv4(),
        provider: service.provider || '',
        model: service.model || '',
        isManualInput: false,
        weight: service.weight || 0,
        active: service.active !== undefined ? service.active : true,
        time_window: service.time_window || 0,
        tier: service.tier ?? 0,
        limits: service.limits,
    };
}

/**
 * Compacts tier numbering so tiers are contiguous starting at 0 while
 * preserving relative order: tiers {1, 3} become {0, 1}. Mirrors the
 * backend's save-time normalization (loadbalance.NormalizeServiceTiers) so
 * the graph shows exactly what gets persisted — emptying T0 (delete or move)
 * immediately promotes the tiers below it.
 */
export function normalizeProviderTiers<T extends { tier?: number }>(providers: T[]): T[] {
    const distinct = [...new Set(providers.map((p) => p.tier ?? 0))].sort((a, b) => a - b);
    const rank = new Map(distinct.map((tier, index) => [tier, index]));
    return providers.map((p) => ({ ...p, tier: rank.get(p.tier ?? 0)! }));
}

/**
 * Normalizes every tier pool of a ConfigRecord: the default provider pool and
 * each smart-routing partition are independent pools, compacted separately —
 * mirroring the backend's normalizeRuleServiceTiers so a save can never
 * persist a shape the graph isn't already showing.
 */
export function normalizeConfigRecordTiers(record: ConfigRecord): ConfigRecord {
    return {
        ...record,
        providers: normalizeProviderTiers(record.providers),
        smartRouting: (record.smartRouting || []).map((sr) => ({
            ...sr,
            services: normalizeProviderTiers(sr.services || []),
        })),
    };
}

/**
 * Converts smart routing services to ensure UUID presence
 * NOTE: Also ensures smart routing rules have UUIDs (backend may not preserve them)
 */
function normalizeSmartRoutingServices(smartRouting: SmartRouting[]): SmartRouting[] {
    return smartRouting.map((routing) => ({
        ...routing,
        // Ensure the routing itself has a UUID (backend might not preserve it)
        uuid: routing.uuid || uuidv4(),
        services: (routing.services || []).map((service: ConfigProvider) => ({
            ...service,
            uuid: service.uuid || uuidv4(),
        })),
    }));
}

/**
 * Converts a Rule to ConfigRecord format
 */
export function ruleToConfigRecord(rule: Rule): ConfigRecord {
    const services = rule.services || [];
    // Normalize tiers on load so pre-normalization data (e.g. a persisted
    // T1/T3 gap) renders in the same canonical shape a save would produce.
    const providersList: ConfigProvider[] = normalizeProviderTiers(services.map(serviceToConfigProvider));
    const smartRouting = normalizeSmartRoutingServices(rule.smart_routing || []);

    return {
        uuid: rule.uuid || uuidv4(),
        scenario: rule.scenario,
        requestModel: rule.request_model || '',
        responseModel: rule.response_model || '',
        active: rule.active !== undefined ? rule.active : true,
        providers: providersList,
        description: rule.description,
        flags: apiToFlags(rule.flags),
        smartEnabled: rule.smart_enabled || false,
        smartRouting: smartRouting,
        lbTactic: rule.lb_tactic?.type,
    };
}

/**
 * Returns whether any service in the record has an explicit tier assigned.
 * Used to pick the rule's load-balancing tactic on save: as soon as the
 * user assigns at least one tier, the rule is flipped into the
 * "tier" (direct + fallback) tactic.
 */
function hasTierAssigned(record: ConfigRecord): boolean {
    return record.providers.some((p) => (p.tier ?? 0) > 0);
}

/**
 * Returns the load-balancing tactic payload to send when saving the rule.
 * If any service has a tier assigned we force "tier"; otherwise we
 * preserve the existing tactic so we don't silently clobber what the user
 * (or the backend default) had selected.
 */
export function pickLbTactic(record: ConfigRecord): { type: string; params: Record<string, unknown> } | undefined {
    if (hasTierAssigned(record)) {
        return { type: 'tier', params: { within_tier_tactic: 'random' } };
    }
    if (record.lbTactic) {
        return { type: record.lbTactic, params: {} };
    }
    return undefined;
}

/**
 * Creates a deep copy of a SmartRouting object
 * NOTE: Deep clone is critical to prevent mutation of source data when editing
 */
export function cloneSmartRouting(smartRouting: SmartRouting): SmartRouting {
    return {
        uuid: smartRouting.uuid,
        description: smartRouting.description,
        // Deep clone ops to prevent mutation of nested objects (especially meta)
        ops: smartRouting.ops.map((op) => ({
            uuid: op.uuid,
            position: op.position,
            operation: op.operation,
            value: op.value,
            meta: op.meta ? { ...op.meta } : undefined,
        })),
        // Deep clone services to prevent mutation
        services: smartRouting.services.map((service) => ({
            uuid: service.uuid,
            provider: service.provider,
            model: service.model,
            isManualInput: service.isManualInput,
            weight: service.weight,
            active: service.active,
            time_window: service.time_window,
            tier: service.tier,
            limits: service.limits ? { ...service.limits } : undefined,
        })),
    };
}

/**
 * Creates a new empty SmartRouting object
 */
export function createEmptySmartRouting(): SmartRouting {
    return {
        uuid: uuidv4(),  // Use uuid library instead of crypto.randomUUID() for better compatibility
        description: 'Smart Routing',
        ops: [],
        services: [],
    };
}

/**
 * Validates if a ConfigRecord is ready for auto-save
 */
export function isConfigRecordReadyForSave(configRecord: ConfigRecord): boolean {
    if (!configRecord.requestModel) return false;
    for (const provider of configRecord.providers) {
        if (provider.provider && !provider.model) {
            return false;
        }
    }
    return true;
}

// ============================================================================
// Export Functions
// ============================================================================

export type ExportFormat = 'jsonl' | 'base64';

const BASE64_PREFIX = 'TGB64';
const CURRENT_VERSION = '1.0';

interface ExportMetadata {
    type: 'metadata';
    version: string;
    exported_at: string;
}

interface ExportRule {
    type: 'rule';
    uuid: string;
    scenario: string;
    request_model: string;
    response_model?: string;
    description?: string;
    services: any[];
    active?: boolean;
    flags?: RuleFlagsApi;
    smart_enabled?: boolean;
    smart_routing: any[];
}

interface ExportProvider {
    type: 'provider';
    uuid: string;
    name: string;
    api_base: string;
    api_style: string;
    auth_type: string;
    token?: string;
    oauth_detail?: any;
    enabled: boolean;
    proxy_url?: string;
    timeout?: number;
    tags?: string[];
    models?: any[];
}

// ============================================================================
// Rule flag helpers (registry-driven — no per-flag switch/case needed)
// ============================================================================

const TRUE_VALUES = new Set(['true', '1', 'yes', 'on']);
const FALSE_VALUES = new Set(['false', '0', 'no', 'off']);

export function formatRuleFlags(flags: RuleFlags | undefined, registry: FlagSpec[]): string {
    if (!flags) return '';
    return registry
        .filter((spec) => spec.type !== 'service_ref' && isFlagActive(spec, flags))
        .map((spec) => {
            const val = getFlagValue(flags, spec.key);
            return spec.type === 'bool' ? `${spec.key}=true` : `${spec.key}=${val}`;
        })
        .join(',');
}

export function parseRuleFlags(input: string, registry: FlagSpec[], currentFlags?: RuleFlags): { flags: RuleFlags; error?: string } {
    const flags: RuleFlags = {};
    for (const spec of registry) {
        // Preserve non-text-editable flags (e.g. service_ref) from current state.
        if (spec.type === 'service_ref' && currentFlags) {
            const existing = getFlagValue(currentFlags, spec.key);
            if (existing !== undefined) {
                (flags as Record<string, unknown>)[snakeToCamel(spec.key)] = existing;
                continue;
            }
        }
        (flags as Record<string, unknown>)[snakeToCamel(spec.key)] = flagDefault(spec);
    }

    const trimmed = input.trim();
    if (!trimmed) return { flags };

    const lookup = new Map(registry.map((s) => [s.key, s]));
    const parts = trimmed.split(',').map((part) => part.trim()).filter(Boolean);

    for (const part of parts) {
        const eqIdx = part.indexOf('=');
        if (eqIdx === -1) {
            return { flags, error: `Invalid flag format: "${part}". Use key=value.` };
        }
        const rawKey = part.slice(0, eqIdx).trim();
        const rawValue = part.slice(eqIdx + 1).trim();
        if (!rawKey || rawValue === '') {
            return { flags, error: `Invalid flag format: "${part}". Use key=value.` };
        }

        const spec = lookup.get(rawKey);
        if (!spec) {
            return { flags, error: `Unknown flag "${rawKey}".` };
        }

        switch (spec.type) {
            case 'string':
                (flags as Record<string, unknown>)[snakeToCamel(rawKey)] = rawValue;
                break;
            case 'int': {
                const n = parseInt(rawValue, 10);
                if (isNaN(n) || n < 0) {
                    return { flags, error: `Invalid value for "${rawKey}": "${rawValue}". Use a non-negative integer.` };
                }
                (flags as Record<string, unknown>)[snakeToCamel(rawKey)] = n;
                break;
            }
            case 'enum': {
                const allowed = new Set((spec.options || []).map((o) => o.value).filter(Boolean));
                if (!allowed.has(rawValue)) {
                    return { flags, error: `Invalid value for "${rawKey}": "${rawValue}". Use ${Array.from(allowed).join('/')}.` };
                }
                (flags as Record<string, unknown>)[snakeToCamel(rawKey)] = rawValue;
                break;
            }
            case 'bool': {
                const lower = rawValue.toLowerCase();
                if (TRUE_VALUES.has(lower)) {
                    (flags as Record<string, unknown>)[snakeToCamel(rawKey)] = true;
                } else if (FALSE_VALUES.has(lower)) {
                    (flags as Record<string, unknown>)[snakeToCamel(rawKey)] = false;
                } else {
                    return { flags, error: `Invalid value for "${rawKey}": "${rawValue}". Use true/false.` };
                }
                break;
            }
            default:
                return { flags, error: `Flag "${rawKey}" cannot be set via text input.` };
        }
    }
    return { flags };
}



type ExportNotifier = (message: string, severity: 'success' | 'error') => void;

const toBase64Export = (jsonlContent: string): string => `${BASE64_PREFIX}:${CURRENT_VERSION}:${btoa(jsonlContent)}`;

/**
 * deliverExport is the single pipeline behind every rule/provider export:
 * obtain the content, deliver it (clipboard copy or file download), notify,
 * and surface any failure as an error toast.
 */
async function deliverExport(options: {
    getContent: () => Promise<string>;
    dest: 'clipboard' | 'download';
    /** Download destination only: file name without extension and the export format. */
    basename?: string;
    format?: ExportFormat;
    successMessage: string;
    errorLogMessage: string;
    errorMessage: string;
    onNotification: ExportNotifier;
}): Promise<void> {
    const { getContent, dest, basename, format, successMessage, errorLogMessage, errorMessage, onNotification } = options;
    try {
        const content = await getContent();
        if (dest === 'clipboard') {
            await writeToClipboard(content);
        } else {
            const extension = format === 'jsonl' ? 'jsonl' : 'txt';
            const mimeType = format === 'jsonl' ? 'application/jsonl' : 'text/plain';
            downloadText(content, `${basename}.${extension}`, mimeType);
        }
        onNotification(successMessage, 'success');
    } catch (error) {
        console.error(errorLogMessage, error);
        onNotification(errorMessage, 'error');
    }
}

/**
 * Exports a rule as Base64 and copies to clipboard
 */
export async function exportRuleAsBase64ToClipboard(
    rule: Rule,
    onNotification: ExportNotifier
): Promise<void> {
    await deliverExport({
        getContent: async () => toBase64Export(await buildJsonlExport(rule)),
        dest: 'clipboard',
        successMessage: 'Base64 export copied to clipboard! You can now paste it anywhere.',
        errorLogMessage: 'Error exporting rule to clipboard:',
        errorMessage: 'Failed to copy to clipboard',
        onNotification,
    });
}

/**
 * Exports a rule as JSONL and copies to clipboard
 */
export async function exportRuleAsJsonlToClipboard(
    rule: Rule,
    onNotification: ExportNotifier
): Promise<void> {
    await deliverExport({
        getContent: () => buildJsonlExport(rule),
        dest: 'clipboard',
        successMessage: 'JSONL export copied to clipboard! You can now paste it anywhere.',
        errorLogMessage: 'Error exporting rule to clipboard:',
        errorMessage: 'Failed to copy to clipboard',
        onNotification,
    });
}

/**
 * Exports a single provider to the specified format.
 *
 * Fetches the export payload from the backend (GET /provider-export) rather
 * than building it client-side from the provider object already in memory:
 * the provider list/table only ever holds the masked token (see
 * maskForResponse on the backend), so a client-built export would embed a
 * masked, unusable token. The backend resolves the real token server-side.
 */
export async function exportProvider(
    provider: any,
    format: ExportFormat,
    onNotification: ExportNotifier
): Promise<void> {
    await deliverExport({
        getContent: () => fetchProviderExportContent(provider.uuid, format),
        dest: 'download',
        basename: `${provider.name || 'provider'}-${provider.api_style}`,
        format,
        successMessage: format === 'jsonl'
            ? 'Provider exported successfully!'
            : 'Provider exported as Base64! You can copy and share this file.',
        errorLogMessage: 'Error exporting provider:',
        errorMessage: 'Failed to export provider',
        onNotification,
    });
}

/**
 * Exports a provider as Base64 and copies to clipboard
 */
export async function exportProviderAsBase64ToClipboard(
    provider: any,
    onNotification: ExportNotifier
): Promise<void> {
    await deliverExport({
        getContent: () => fetchProviderExportContent(provider.uuid, 'base64'),
        dest: 'clipboard',
        successMessage: 'Base64 export copied to clipboard! You can now paste it anywhere.',
        errorLogMessage: 'Error exporting provider to clipboard:',
        errorMessage: 'Failed to copy to clipboard',
        onNotification,
    });
}

/**
 * Exports a provider as JSONL and copies to clipboard
 */
export async function exportProviderAsJsonlToClipboard(
    provider: any,
    onNotification: ExportNotifier
): Promise<void> {
    await deliverExport({
        getContent: () => fetchProviderExportContent(provider.uuid, 'jsonl'),
        dest: 'clipboard',
        successMessage: 'JSONL export copied to clipboard! You can now paste it anywhere.',
        errorLogMessage: 'Error exporting provider to clipboard:',
        errorMessage: 'Failed to copy to clipboard',
        onNotification,
    });
}

/**
 * Calls the backend provider-export endpoint and returns the encoded
 * content, raising if the request failed.
 */
async function fetchProviderExportContent(uuid: string, format: ExportFormat): Promise<string> {
    const result = await api.exportProvider(uuid, format);
    if (!result?.success || !result?.data?.data) {
        throw new Error(result?.error || 'Failed to export provider');
    }
    return result.data.data;
}

/**
 * Builds the JSONL export content for a rule
 */
async function buildJsonlExport(rule: Rule): Promise<string> {
    // Collect unique provider UUIDs from services
    const providerUuids = new Set<string>();
    (rule.services || []).forEach((service: any) => {
        if (service.provider) providerUuids.add(service.provider);
    });

    // Fetch all providers
    const providersData: any[] = [];
    for (const uuid of providerUuids) {
        try {
            const result = await api.getProvider(uuid);
            if (result.success && result.data) providersData.push(result.data);
        } catch (error) {
            console.error(`Failed to fetch provider ${uuid}:`, error);
        }
    }

    return buildJsonlLines([
        createMetadataLine(),
        createRuleLine(rule),
        ...providersData.map(createProviderLine)
    ]);
}

// Helper functions for building export lines
function createMetadataLine(): string {
    return JSON.stringify({
        type: 'metadata',
        version: CURRENT_VERSION,
        exported_at: new Date().toISOString()
    } as ExportMetadata);
}

function createRuleLine(rule: Rule): string {
    return JSON.stringify({
        type: 'rule',
        uuid: rule.uuid,
        scenario: rule.scenario,
        request_model: rule.request_model,
        response_model: rule.response_model,
        description: rule.description,
        services: rule.services || [],
        active: rule.active,
        flags: rule.flags,
        smart_enabled: rule.smart_enabled,
        smart_routing: rule.smart_routing || [],
    } as ExportRule);
}

function createProviderLine(provider: any): string {
    return JSON.stringify({
        type: 'provider',
        uuid: provider.uuid,
        name: provider.name,
        api_base: provider.api_base,
        api_style: provider.api_style,
        auth_type: provider.auth_type || 'api_key',
        token: provider.token,
        oauth_detail: provider.oauth_detail,
        enabled: provider.enabled,
        proxy_url: provider.proxy_url,
        timeout: provider.timeout,
        tags: provider.tags,
        models: provider.models,
    } as ExportProvider);
}

function buildJsonlLines(lines: string[]): string {
    return lines.join('\n');
}

import type {ConfigProvider, ConfigRecord, RuleFlags} from '../RoutingGraphTypes';
import type {Provider} from '@/types/provider';

type Service = Pick<ConfigProvider, 'provider' | 'model' | 'active'>;
type Routing = Pick<ConfigRecord, 'smartEnabled' | 'smartRouting'> & {providers: Service[]};

export function declaredMode(service: Service, providers: Provider[]) {
    const upstream = providers.find(p => p.uuid === service.provider);
    if (upstream?.api_style === 'anthropic') return 'anthropic';
    if (upstream?.api_style !== 'openai') return undefined;
    return upstream.model_endpoint_modes?.[service.model] ?? upstream.openai_endpoint_mode;
}

// Overrides apply to the entire rule. A fallback or smart route with a
// different (or unknown) declaration must keep its own routing behavior.
function preset(record: Routing, providers: Provider[]) {
    const smart = record.smartEnabled ? record.smartRouting?.flatMap(r => r.services) : [];
    const modes = new Set([...record.providers, ...(smart ?? [])]
        .filter(s => s.active !== false && s.provider && s.model)
        .map(s => declaredMode(s, providers)));
    const [mode] = modes;
    return modes.size === 1 ? mode : undefined;
}

export function endpointFlags(record: Routing & {flags?: RuleFlags}, providers: Provider[]): RuleFlags {
    const flags = record.flags ?? {};
    if (flags.openaiEndpointOverride || flags.anthropicEndpointOverride) return flags;
    switch (preset(record, providers)) {
        case 'responses': return {...flags, openaiEndpointOverride: 'responses'};
        case 'anthropic': return {...flags, anthropicEndpointOverride: 'anthropic'};
        default: return flags;
    }
}

// The menu writes both flags, including the opposite "auto". A matching
// single-flag preset stays derived while editing, even before a save completes.
export function editableFlags(record: ConfigRecord, providers: Provider[]): RuleFlags {
    const flags = record.flags ?? {};
    const {openaiEndpointOverride, anthropicEndpointOverride, ...rest} = flags;
    if (openaiEndpointOverride && anthropicEndpointOverride) return flags;
    const saved = openaiEndpointOverride || anthropicEndpointOverride;
    if ((saved === 'responses' || saved === 'anthropic') && saved === preset(record, providers)) return rest;
    return flags;
}

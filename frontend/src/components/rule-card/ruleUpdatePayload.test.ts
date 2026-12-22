import { editableFlags } from './upstreamEndpoint';
import { buildRuleUpdatePayload } from './ruleUpdatePayload';
import type { ConfigRecord, Rule } from '@/components/RoutingGraphTypes';

const baseRule: Pick<Rule, 'uuid' | 'scenario'> = {
    uuid: 'rule-1',
    scenario: 'anthropic',
};

function makeConfig(overrides: Partial<ConfigRecord> = {}): ConfigRecord {
    return {
        uuid: 'rule-1',
        scenario: 'anthropic',
        requestModel: 'gpt-4',
        responseModel: '',
        active: true,
        description: 'desc',
        flags: { cursorCompat: true, skipUsage: true },
        providers: [
            { uuid: 'svc-1', provider: 'prov-1', model: 'old-model', tier: 0 },
        ],
        smartEnabled: false,
        smartRouting: [],
        ...overrides,
    };
}

describe('buildRuleUpdatePayload', () => {
    it('includes flags (snake_case) so switching a model never wipes them', () => {
        // Simulate the model-select path: same config, but the service model
        // swapped to a new model — flags must survive the update payload.
        const switched = makeConfig({
            providers: [{ uuid: 'svc-1', provider: 'prov-2', model: 'new-model', tier: 0 }],
        });

        const payload = buildRuleUpdatePayload(baseRule, switched);

        expect(payload.flags).toEqual({ cursor_compat: true, skip_usage: true });
        expect(payload.services).toEqual([
            { provider: 'prov-2', model: 'new-model', weight: 0, active: true, time_window: 0, tier: 0 },
        ]);
    });

    it('emits an empty flags object (never undefined) when the rule has no flags', () => {
        const payload = buildRuleUpdatePayload(baseRule, makeConfig({ flags: undefined }));
        expect(payload.flags).toEqual({});
    });

    it('carries the full set of replace-semantics fields', () => {
        const payload = buildRuleUpdatePayload(baseRule, makeConfig());
        expect(payload).toMatchObject({
            uuid: 'rule-1',
            scenario: 'anthropic',
            request_model: 'gpt-4',
            response_model: '',
            active: true,
            description: 'desc',
            smart_enabled: false,
            smart_routing: [],
        });
    });

    it('drops services missing a provider or model', () => {
        const payload = buildRuleUpdatePayload(
            baseRule,
            makeConfig({
                providers: [
                    { uuid: 'a', provider: 'prov-1', model: 'm1' },
                    { uuid: 'b', provider: '', model: 'm2' },
                    { uuid: 'c', provider: 'prov-3', model: '' },
                ],
            }),
        );
        expect(payload.services).toEqual([
            { provider: 'prov-1', model: 'm1', weight: 0, active: true, time_window: 0, tier: 0 },
        ]);
    });
});

describe('tier normalization', () => {
    it('compacts tier gaps in the payload (contiguous from 0)', () => {
        const gappy = makeConfig({
            providers: [
                { uuid: 'svc-1', provider: 'prov-1', model: 'a', tier: 1 },
                { uuid: 'svc-2', provider: 'prov-1', model: 'b', tier: 3 },
                { uuid: 'svc-3', provider: 'prov-1', model: 'c', tier: 3 },
            ],
        });

        const payload = buildRuleUpdatePayload(baseRule, gappy);

        expect(payload.services.map((s) => s.tier)).toEqual([0, 1, 1]);
    });

    it('normalizes after the filter, so a dropped incomplete entry closes its tier', () => {
        const withIncomplete = makeConfig({
            providers: [
                // Incomplete (no model) entry holds T0 alone — it is filtered
                // out of the payload, so the survivors must renumber from 0.
                { uuid: 'svc-0', provider: 'prov-1', model: '', tier: 0 },
                { uuid: 'svc-1', provider: 'prov-1', model: 'a', tier: 1 },
                { uuid: 'svc-2', provider: 'prov-1', model: 'b', tier: 2 },
            ],
        });

        const payload = buildRuleUpdatePayload(baseRule, withIncomplete);

        expect(payload.services.map((s) => s.tier)).toEqual([0, 1]);
    });
});

describe('upstream endpoint presets', () => {
    const provider = {
        uuid: 'prov-1', name: 'relay', api_style: 'openai', enabled: true,
        api_base: '', token: '', no_key_required: false, model_endpoint_modes: {'old-model': 'responses'},
    };

    it('saves the model preset independently of the downstream scenario', () => {
        const payload = buildRuleUpdatePayload(baseRule, makeConfig(), [provider]);
        expect(payload.scenario).toBe('anthropic');
        expect(payload.flags).toEqual({cursor_compat: true, skip_usage: true, openai_endpoint_override: 'responses'});
    });

    it('forces Anthropic for an Anthropic upstream and preserves explicit choices', () => {
        const providers = [{...provider, api_style: 'anthropic'}];
        expect(buildRuleUpdatePayload(baseRule, makeConfig(), providers).flags.anthropic_endpoint_override).toBe('anthropic');
        const config = makeConfig({flags: {openaiEndpointOverride: 'chat'}});
        expect(buildRuleUpdatePayload(baseRule, config, providers).flags).toEqual({openai_endpoint_override: 'chat'});
    });

    it('replaces a saved preset on rebind but keeps a manual selection', () => {
        const providers = [provider, {...provider, uuid: 'new', api_style: 'anthropic'}];
        const config = makeConfig({flags: {openaiEndpointOverride: 'responses'}});
        config.flags = editableFlags(config, providers);
        expect(config.flags).toEqual({});
        config.providers[0].provider = 'new';
        expect(buildRuleUpdatePayload(baseRule, config, providers).flags).toEqual({anthropic_endpoint_override: 'anthropic'});
        config.flags = {openaiEndpointOverride: 'responses', anthropicEndpointOverride: 'auto'};
        expect(editableFlags(config, providers)).toEqual(config.flags);
        expect(buildRuleUpdatePayload(baseRule, config, providers).flags.openai_endpoint_override).toBe('responses');
    });

    it('uses only enabled smart routes when deciding whether the preset is safe', () => {
        const config = makeConfig({smartRouting: [{
            uuid: 'smart', description: '', ops: [],
            services: [{uuid: 'other', provider: provider.uuid, model: 'unknown'}],
        }]});
        expect(buildRuleUpdatePayload(baseRule, config, [provider]).flags.openai_endpoint_override).toBe('responses');
        config.smartEnabled = true;
        expect(buildRuleUpdatePayload(baseRule, config, [provider]).flags.openai_endpoint_override).toBeUndefined();
    });

    it('does not force the primary preset on unknown fallback models', () => {
        const config = makeConfig();
        config.providers.push({...config.providers[0], model: 'unknown', tier: 1});
        expect(buildRuleUpdatePayload(baseRule, config, [provider]).flags.openai_endpoint_override).toBeUndefined();
    });
});

import {useEffectEvent, useLayoutEffect, useRef, useState} from 'react';
import type {Provider} from '@/types/provider';
import {declaredMode, endpointFlags} from '@/components/rule-card/upstreamEndpoint';
import {runProbe} from '@/components/probe/runProbe';
import {notify} from '@/utils/notify';
import type {ConfigProvider, ConfigRecord} from '@/components/RoutingGraphTypes';

export interface UseResponsesToggleOptions {
    record: ConfigRecord;
    providers?: Provider[];
    /** The rule's highest-priority active service, or undefined if it has none. */
    primaryService: ConfigProvider | undefined;
    onUpdateRecord?: (field: keyof ConfigRecord, value: any) => void;
}

export interface UseResponsesToggleResult {
    selection: OpenAIEndpointSelection;
    probing: boolean;
    onSelect: (selection: OpenAIEndpointSelection) => Promise<void>;
}

// The rule's single upstream-endpoint choice. chat/responses are the
// openaiEndpointOverride flag; anthropic is the anthropicEndpointOverride flag
// ("Force Anthropic style"). The two flags are never both set from here:
// forcing the Anthropic style makes the OpenAI endpoint choice moot, so picking
// one clears the other.
export type OpenAIEndpointSelection = 'auto' | 'chat' | 'responses' | 'anthropic';

export function useResponsesToggle({
    record,
    providers = [],
    primaryService,
    onUpdateRecord,
}: UseResponsesToggleOptions): UseResponsesToggleResult {
    const [probing, setProbing] = useState(false);
    const flags = endpointFlags(record, providers);
    const mode = primaryService && declaredMode(primaryService, providers);
    const supportsResponses = mode === 'responses' || mode === 'both';
    const rawSelection = flags.openaiEndpointOverride;
    const selection: OpenAIEndpointSelection = flags.anthropicEndpointOverride === 'anthropic'
        ? 'anthropic'
        : rawSelection === 'chat' || rawSelection === 'responses' ? rawSelection : 'auto';

    // A probe can finish after another field was edited. Always merge into
    // the latest record and use its save callback.
    const save = (next: OpenAIEndpointSelection) => onUpdateRecord?.('flags', {
        ...record.flags,
        openaiEndpointOverride: next === 'anthropic' ? 'auto' : next,
        anthropicEndpointOverride: next === 'anthropic' ? 'anthropic' : 'auto',
    });
    const latestSave = useRef(save);
    useLayoutEffect(() => { latestSave.current = save; });

    const probeId = useRef(0);
    const checkResponses = async (service: ConfigProvider, recheck: boolean) => {
        const id = ++probeId.current;
        setProbing(true);
        let error: string | undefined;
        try {
            const result = await runProbe({
                target_type: 'provider',
                provider_uuid: service.provider,
                model: service.model,
                stream: false,
                direct: true,
                protocol: 'openai_responses',
            });
            if (!result.success) error = result.error?.message || 'This provider/model does not appear to support the Responses API.';
        } catch (err) {
            error = (err instanceof Error && err.message) || 'Failed to check Responses API support.';
        }
        if (id !== probeId.current) return;
        setProbing(false);
        if (error) {
            if (recheck) latestSave.current('auto');
            notify.error(error, {title: recheck ? 'Endpoint returned to Auto' : 'Responses API check failed'});
        } else if (!recheck) {
            latestSave.current('responses');
            notify.success('Native Responses API enabled for this rule.');
        }
    };

    // Only recheck on a change of target, never on mount or a flag edit.
    const target = JSON.stringify([record.uuid, primaryService?.provider, primaryService?.model]);
    const previousTarget = useRef(target);
    const recheck = useEffectEvent(() => {
        if (primaryService) void checkResponses(primaryService, true);
    });
    useLayoutEffect(() => {
        const changed = previousTarget.current !== target;
        previousTarget.current = target;
        setProbing(false);
        if (changed && selection === 'responses' && !supportsResponses) {
            recheck();
        }
        // Invalidate both manual probes and rechecks on change or unmount.
        return () => { probeId.current++; };
    }, [target, selection, supportsResponses]);

    const onSelect = async (next: OpenAIEndpointSelection) => {
        if (next === selection || probing) return;
        if (next === 'responses' && !supportsResponses) {
            if (primaryService) await checkResponses(primaryService, false);
            return;
        }
        save(next);
    };

    return {selection, probing, onSelect};
}

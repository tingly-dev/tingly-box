import {act, renderHook, waitFor} from '@testing-library/react';
import {vi} from 'vitest';
import type {Mock} from 'vitest';
import {useResponsesToggle} from './useResponsesToggle';
import {runProbe} from '@/components/probe/runProbe';
import {notify} from '@/utils/notify';
import type {ConfigProvider, ConfigRecord} from '@/components/RoutingGraphTypes';

vi.mock('@/components/probe/runProbe');
vi.mock('@/utils/notify', () => ({
    notify: {success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn()},
}));

const mockRunProbe = runProbe as Mock;

function makeRecord(flags: ConfigRecord['flags'] = {}): ConfigRecord {
    return {
        uuid: 'rule-1', scenario: 'codex', requestModel: 'gpt-5', responseModel: 'gpt-5',
        active: true, providers: [], flags,
    };
}

function makeService(overrides: Partial<ConfigProvider> = {}): ConfigProvider {
    return {uuid: 'svc-1', provider: 'prov-1', model: 'gpt-5', active: true, ...overrides};
}

beforeEach(() => {
    mockRunProbe.mockReset();
    (notify.success as Mock).mockReset();
    (notify.error as Mock).mockReset();
});

describe('useResponsesToggle', () => {
    it('enables the flag after a successful probe', async () => {
        mockRunProbe.mockResolvedValue({success: true});
        const onUpdateRecord = vi.fn();
        const record = makeRecord();
        const service = makeService();

        const {result} = renderHook(() => useResponsesToggle({record, primaryService: service, onUpdateRecord}));
        expect(result.current.selection).toBe('auto');

        await act(async () => {
            await result.current.onSelect('responses');
        });

        expect(mockRunProbe).toHaveBeenCalledWith(expect.objectContaining({
            target_type: 'provider',
            provider_uuid: 'prov-1',
            model: 'gpt-5',
            direct: true,
            protocol: 'openai_responses',
        }));
        expect(onUpdateRecord).toHaveBeenCalledWith('flags', expect.objectContaining({openaiEndpointOverride: 'responses'}));
        expect(notify.success).toHaveBeenCalled();
    });

    it('does not set the flag when the probe fails', async () => {
        mockRunProbe.mockResolvedValue({success: false, error: {message: 'not supported'}});
        const onUpdateRecord = vi.fn();
        const record = makeRecord();

        const {result} = renderHook(() => useResponsesToggle({record, primaryService: makeService(), onUpdateRecord}));

        await act(async () => {
            await result.current.onSelect('responses');
        });

        expect(onUpdateRecord).not.toHaveBeenCalled();
        expect(notify.error).toHaveBeenCalled();
    });

    it('selecting Auto never probes and retains automatic routing', async () => {
        const onUpdateRecord = vi.fn();
        const record = makeRecord({openaiEndpointOverride: 'responses'});

        const {result} = renderHook(() => useResponsesToggle({record, primaryService: makeService(), onUpdateRecord}));
        expect(result.current.selection).toBe('responses');

        await act(async () => {
            await result.current.onSelect('auto');
        });

        expect(mockRunProbe).not.toHaveBeenCalled();
        expect(onUpdateRecord).toHaveBeenCalledWith('flags', expect.objectContaining({openaiEndpointOverride: 'auto'}));
    });

    it('forces Chat without probing', async () => {
        const onUpdateRecord = vi.fn();
        const {result} = renderHook(() => useResponsesToggle({
            record: makeRecord({openaiEndpointOverride: 'responses'}),
            primaryService: makeService(),
            onUpdateRecord,
        }));

        await act(async () => {
            await result.current.onSelect('chat');
        });

        expect(mockRunProbe).not.toHaveBeenCalled();
        expect(onUpdateRecord).toHaveBeenCalledWith('flags', expect.objectContaining({openaiEndpointOverride: 'chat'}));
    });

    it('forces the Anthropic style without probing and clears the OpenAI override', async () => {
        const onUpdateRecord = vi.fn();
        const {result} = renderHook(() => useResponsesToggle({
            record: makeRecord({openaiEndpointOverride: 'responses'}),
            primaryService: makeService(),
            onUpdateRecord,
        }));

        await act(async () => {
            await result.current.onSelect('anthropic');
        });

        expect(mockRunProbe).not.toHaveBeenCalled();
        expect(onUpdateRecord).toHaveBeenCalledWith('flags', expect.objectContaining({
            openaiEndpointOverride: 'auto',
            anthropicEndpointOverride: 'anthropic',
        }));
    });

    it('reads the forced Anthropic style and clears it when another endpoint is picked', async () => {
        const onUpdateRecord = vi.fn();
        const {result} = renderHook(() => useResponsesToggle({
            record: makeRecord({anthropicEndpointOverride: 'anthropic'}),
            primaryService: makeService(),
            onUpdateRecord,
        }));
        expect(result.current.selection).toBe('anthropic');

        await act(async () => {
            await result.current.onSelect('auto');
        });

        expect(onUpdateRecord).toHaveBeenCalledWith('flags', expect.objectContaining({
            openaiEndpointOverride: 'auto',
            anthropicEndpointOverride: 'auto',
        }));
    });

    it('re-validates and reverts when the bound provider/model changes while enabled', async () => {
        mockRunProbe.mockResolvedValue({success: false, error: {message: 'no longer supported'}});
        const onUpdateRecord = vi.fn();
        const record = makeRecord({openaiEndpointOverride: 'responses'});

        const {rerender} = renderHook(
            ({service}) => useResponsesToggle({record, primaryService: service, onUpdateRecord}),
            {initialProps: {service: makeService({model: 'gpt-5'})}},
        );

        // No probe on initial mount, even though the flag is already 'responses'.
        expect(mockRunProbe).not.toHaveBeenCalled();

        rerender({service: makeService({model: 'gpt-5-mini'})});

        await waitFor(() => expect(onUpdateRecord).toHaveBeenCalledWith(
            'flags',
            expect.objectContaining({openaiEndpointOverride: 'auto'}),
        ));
        expect(mockRunProbe).toHaveBeenCalledWith(expect.objectContaining({model: 'gpt-5-mini'}));
    });

    it('does not re-validate on model change when the flag is not enabled', async () => {
        const onUpdateRecord = vi.fn();
        const record = makeRecord(); // openaiEndpointOverride unset

        const {rerender} = renderHook(
            ({service}) => useResponsesToggle({record, primaryService: service, onUpdateRecord}),
            {initialProps: {service: makeService({model: 'gpt-5'})}},
        );

        rerender({service: makeService({model: 'gpt-5-mini'})});

        // Give any accidental async work a tick to run, then assert nothing fired.
        await act(async () => {
            await Promise.resolve();
        });
        expect(mockRunProbe).not.toHaveBeenCalled();
        expect(onUpdateRecord).not.toHaveBeenCalled();
    });
});

describe('declared upstream endpoints', () => {
    const provider = {
        uuid: 'prov-1', name: 'renamed', api_style: 'openai', enabled: true,
        api_base: '', token: '', no_key_required: false, openai_endpoint_mode: 'responses',
        model_endpoint_modes: {dual: 'both', legacy: 'chat'},
    };
    const service = makeService();
    const record = {...makeRecord(), providers: [service]};

    it('shows the declared preset without writing on mount, and respects explicit Auto', async () => {
        const onUpdateRecord = vi.fn();
        const {result, rerender} = renderHook(
            (flags: ConfigRecord['flags']) => useResponsesToggle({
                record: {...record, flags}, primaryService: service, providers: [provider], onUpdateRecord,
            }), {initialProps: {}},
        );
        expect(result.current.selection).toBe('responses');
        expect(onUpdateRecord).not.toHaveBeenCalled();
        rerender({openaiEndpointOverride: 'auto'});
        expect(result.current.selection).toBe('auto');
        await act(() => result.current.onSelect('responses'));
        expect(mockRunProbe).not.toHaveBeenCalled();
        expect(onUpdateRecord).toHaveBeenCalledWith('flags', {
            openaiEndpointOverride: 'responses', anthropicEndpointOverride: 'auto',
        });
    });

    it('uses model declarations ahead of the provider and skips rechecks on known targets', async () => {
        const {result, rerender} = renderHook((model: string) => useResponsesToggle({
            record: {...record, flags: {openaiEndpointOverride: 'responses'}},
            primaryService: makeService({model}), providers: [provider],
        }), {initialProps: 'legacy'});
        rerender('dual');
        rerender('other');
        expect(mockRunProbe).not.toHaveBeenCalled();
        mockRunProbe.mockResolvedValue({success: true});
        rerender('legacy');
        await waitFor(() => expect(result.current.probing).toBe(false));
        expect(mockRunProbe).toHaveBeenCalledTimes(1);
    });

    it('merges a successful probe into the latest flags and save callback', async () => {
        let resolve!: (r: {success: boolean}) => void;
        mockRunProbe.mockReturnValue(new Promise(done => { resolve = done; }));
        const before = vi.fn();
        const after = vi.fn();
        const {result, rerender} = renderHook((edited: boolean) => useResponsesToggle({
            record: makeRecord({skipUsage: edited}), primaryService: service,
            onUpdateRecord: edited ? after : before,
        }), {initialProps: false});
        act(() => { void result.current.onSelect('responses'); });
        rerender(true);
        await act(async () => resolve({success: true}));
        expect(before).not.toHaveBeenCalled();
        expect(after).toHaveBeenCalledWith('flags', expect.objectContaining({
            openaiEndpointOverride: 'responses', skipUsage: true,
        }));
    });

    it('ignores a late probe after switching to a declared upstream', async () => {
        let resolve!: (r: {success: boolean}) => void;
        mockRunProbe.mockReturnValue(new Promise(done => { resolve = done; }));
        const onUpdateRecord = vi.fn();
        const {result, rerender} = renderHook((model: string) => useResponsesToggle({
            record: makeRecord(), primaryService: makeService({model}), providers: [provider], onUpdateRecord,
        }), {initialProps: 'legacy'});
        act(() => { void result.current.onSelect('responses'); });
        rerender('other');
        await act(async () => resolve({success: true}));
        expect(result.current.probing).toBe(false);
        expect(onUpdateRecord).not.toHaveBeenCalled();
    });
});

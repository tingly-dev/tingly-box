import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_DRAWING_ID } from '@/features/image/imageProfileTypes';
import { dropProfileSession, useImageGenRuns } from './useImageGenRuns';

const mocks = vi.hoisted(() => ({
    generate: vi.fn(),
    edit: vi.fn(),
    save: vi.fn(),
}));

vi.mock('@/services/modelApi', () => ({
    getOpenAIClient: async () => ({ images: { generate: mocks.generate, edit: mocks.edit } }),
}));
vi.mock('@/features/image/utils/playgroundSession', () => ({
    loadPlaygroundSession: async () => ({
        runs: [{ id: 'old', prompt: 'sea', images: [], createdAt: 1 }],
        imports: [{ id: 'sunset', name: 'sunset.png', createdAt: 2 }],
    }),
    savePlaygroundSession: mocks.save,
}));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_key: string, options: { defaultValue: string }) => options.defaultValue }),
}));
vi.mock('./useImageGenRefs', () => ({ readImageSize: async () => null }));
vi.mock('@tingly/vision', () => ({ extensionForMime: () => 'png', fetchBlob: async () => new Blob(['image'], { type: 'image/png' }) }));

const request = { prompt: 'a fox', model: 'image-rule', size: '1024x1024', quality: 'auto' as const, count: 1, sources: [] };

describe('image thinking effort transport', () => {
    beforeEach(() => {
        mocks.generate.mockReset().mockResolvedValue({ data: [] });
        mocks.edit.mockReset().mockResolvedValue({ data: [] });
        mocks.save.mockClear();
    });
    afterEach(() => cleanup());

    it('sends GIF controls on retry and keeps animated bytes', async () => {
        const b64_json = 'R0lGODlhBAAEAIEAAP8AAAAAAAAAAAAAACH/C05FVFNDQVBFMi4wAwEAAAAh+QQACgAAACwAAAAABAAEAAAICQABCBxIsCCAgAAh+QQBCgABACwAAAAABAAEAIEAAP8AAAAAAAAAAAAICQABCBxIsCCAgAA7';
        mocks.generate.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ data: [{ b64_json }] });
        const output = { format: 'gif' as const, frames: 2, durationMs: 100 };
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'gif'));
        await act(async () => { await result.current.runGeneration({ ...request, output }); });
        await act(async () => { await result.current.handleRetry(result.current.runs[0]); });
        expect(mocks.generate).toHaveBeenLastCalledWith(expect.objectContaining({
            output_format: 'gif', frame_count: 2, frame_duration_ms: 100,
        }), expect.anything());
        expect(mocks.generate.mock.calls[1][0]).not.toHaveProperty('reasoning_effort');
        expect(result.current.runs[0].output).toEqual(output);
        const blob = result.current.runs[0].images[0].blob!;
        expect(blob.type).toBe('image/gif');
        expect(blob.size).toBe(atob(b64_json).length);
    });

    it('preserves requested count for SVG edits without frame or author overrides and keeps the original XML', async () => {
        const svg = '<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><rect width="4" height="4"/></svg>';
        mocks.edit.mockResolvedValue({ output_format: 'svg', data: [{ b64_json: btoa(svg) }] });
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'svg'));
        const file = new File(['image'], 'reference.png', { type: 'image/png' });
        await act(async () => { await result.current.runGeneration({ ...request, output: { format: 'svg' }, count: 4, sources: [{ file, previewUrl: 'blob:x' }] }); });
        const body = mocks.edit.mock.calls[0][0];
        expect(body).toMatchObject({ n: 4, output_format: 'svg', image: file });
        expect(body).not.toHaveProperty('frame_count');
        expect(body).not.toHaveProperty('frame_duration_ms');
        expect(body).not.toHaveProperty('svg');
        expect(body).not.toHaveProperty('reasoning_effort');
        expect(result.current.runs[0].images[0].blob).toMatchObject({ type: 'image/svg+xml', size: svg.length });
    });

    it('sends SVG author options only for SVG on both generation and edit', async () => {
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'author'));
        const output = { format: 'svg' as const, author: 'author-model', effort: 'high' };
        const file = new File(['image'], 'ref.png', { type: 'image/png' });
        await act(async () => { await result.current.runGeneration({ ...request, output }); });
        await act(async () => { await result.current.runGeneration({ ...request, output, sources: [{ file, previewUrl: 'blob:x' }] }); });
        for (const mock of [mocks.generate, mocks.edit]) {
            expect(mock.mock.calls[0][0].svg).toEqual({ model: 'author-model', reasoning: { effort: 'high' } });
            expect(mock.mock.calls[0][0]).not.toHaveProperty('frame_count');
        }
        await act(async () => { await result.current.runGeneration({ ...request, output: { format: 'gif', frames: 2, durationMs: 100 } }); });
        expect(mocks.generate.mock.calls[1][0]).not.toHaveProperty('svg');
        await act(async () => { await result.current.runGeneration(request); });
        const body = mocks.generate.mock.calls[2][0];
        for (const key of ['svg', 'output_format', 'frame_count', 'frame_duration_ms']) expect(body).not.toHaveProperty(key);
    });

    it('sends unfiltered GIF options and surfaces the server error', async () => {
        mocks.edit.mockRejectedValue({ status: 400, error: { message: 'GIF output does not support a mask' } });
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'gif-mask'));
        const file = new File(['image'], 'ref.gif', { type: 'image/gif' });
        const mask = new File(['mask'], 'mask.png', { type: 'image/png' });
        await act(async () => { await result.current.runGeneration({ ...request,
            output: { format: 'gif', frames: 17, durationMs: 3000 },
            sources: [{ file, previewUrl: 'blob:x', mask: { file: mask, previewUrl: 'blob:mask', layers: { size: { width: 1, height: 1 }, strokes: [], inverted: false } } }],
        }); });
        expect(mocks.edit).toHaveBeenCalledWith(expect.objectContaining({
            output_format: 'gif', frame_count: 17, frame_duration_ms: 3000, mask, image: file,
        }), expect.anything());
        expect(result.current.runs[0].error).toBe('400: GIF output does not support a mask');
    });

    it('rejects a PNG fallback even when the provider reports GIF', async () => {
        mocks.generate.mockResolvedValue({ output_format: 'gif', data: [{ b64_json: 'iVBORw0KGgo=' }] });
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'fallback'));
        await act(async () => { await result.current.runGeneration({ ...request, output: { format: 'gif', frames: 9, durationMs: 200 } }); });
        expect(result.current.runs[0].status).toBe('failed');
    });

    it('routes a first run into the new drawing and preserves prompt identity on retry', async () => {
        mocks.generate.mockRejectedValueOnce(new Error('offline'));
        const blank = renderHook(() => useImageGenRuns(vi.fn()));
        await act(async () => { await blank.result.current.runGeneration({ ...request, promptId: 'p2', promptName: 'Night' }, 'new-drawing'); });
        expect(blank.result.current.runs).toHaveLength(0);
        const drawing = renderHook(() => useImageGenRuns(vi.fn(), 'new-drawing'));
        const failed = drawing.result.current.runs[0];
        expect(failed.status).toBe('failed');
        await act(async () => { await drawing.result.current.handleRetry(failed); });
        expect(drawing.result.current.runs).toMatchObject([{ status: 'completed', promptId: 'p2', promptName: 'Night' }]);
    });

    it('sends auto unchanged and keeps it in the durable run', async () => {
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'effort-auto'));
        await act(async () => { await result.current.runGeneration(request); });
        expect(mocks.generate).toHaveBeenCalledWith(expect.objectContaining({ reasoning_effort: 'auto' }), expect.anything());
        expect(result.current.runs[0].reasoningEffort).toBe('auto');
        await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({
            runs: expect.arrayContaining([expect.objectContaining({ profileId: 'effort-auto', reasoningEffort: 'auto' })]),
        })));
    });

    it('preserves the original effort when retrying a failed generation', async () => {
        mocks.generate.mockRejectedValueOnce(new Error('upstream unavailable'));
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'effort-retry'));
        await act(async () => { await result.current.runGeneration({ ...request, reasoningEffort: 'high' }); });
        const failed = result.current.runs[0];
        expect(failed.status).toBe('failed');
        await act(async () => { await result.current.handleRetry(failed); });
        expect(mocks.generate).toHaveBeenLastCalledWith(expect.objectContaining({ reasoning_effort: 'high' }), expect.anything());
        expect(result.current.runs).toHaveLength(1);
        expect(result.current.runs[0].reasoningEffort).toBe('high');
    });

    it('carries the same hint with image edits', async () => {
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'effort-edit'));
        const file = new File(['image'], 'reference.png', { type: 'image/png' });
        await act(async () => {
            await result.current.runGeneration({ ...request, reasoningEffort: 'medium', sources: [{ file, previewUrl: 'blob:reference' }] });
        });
        expect(mocks.edit).toHaveBeenCalledWith(expect.objectContaining({ image: file, reasoning_effort: 'medium' }), expect.anything());
        expect(result.current.runs[0].reasoningEffort).toBe('medium');
    });

    it('retries older history without a stored effort as auto', async () => {
        const { result } = renderHook(() => useImageGenRuns(vi.fn(), 'effort-legacy'));
        await act(async () => {
            await result.current.handleRetry({ ...request, id: 'old-run', endpoint: 'generations', createdAt: 1, images: [], status: 'failed' });
        });
        expect(mocks.generate).toHaveBeenCalledWith(expect.objectContaining({ reasoning_effort: 'auto' }), expect.anything());
    });
});


it('scopes old records to Default and protects them from session and bulk deletion', async () => {
    const drawing = renderHook(() => useImageGenRuns(vi.fn(), DEFAULT_DRAWING_ID));
    const blank = renderHook(() => useImageGenRuns(vi.fn()));
    await waitFor(() => expect(drawing.result.current.imported).toHaveLength(1));
    act(() => {
        dropProfileSession(DEFAULT_DRAWING_ID);
        drawing.result.current.clearSession();
        blank.result.current.clearSession();
    });
    expect(drawing.result.current.runs.map(item => item.id)).toEqual(['old']);
    expect(drawing.result.current.imported.map(item => item.id)).toEqual(['sunset']);
    expect(blank.result.current.runs).toEqual([]);
    expect(blank.result.current.imported).toEqual([]);
    cleanup();
});


it('does not restore a deleted drawing when image decoding finishes late', async () => {
    const view = renderHook(() => useImageGenRuns(vi.fn(), 'deleted'));
    await act(async () => {
        const pending = view.result.current.handleImportImages([new File(['a'], 'a.png', { type: 'image/png' })]);
        dropProfileSession('deleted');
        await pending;
    });
    expect(view.result.current.imported).toEqual([]);
    view.unmount();
});

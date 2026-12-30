import { describe, it, expect, vi } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { DEFAULT_DRAWING_ID } from './imageProfileTypes';
import { createImageProfile, ensureDefaultDrawing, removeImageProfile, reviveProfile, updateImageProfile, useImageProfiles } from './imageProfileStore';
import type { ImageProfile } from './imageProfileTypes';

const profile = (previewUrls: string[]): ImageProfile => ({
    id: 'p1',
    name: 'p',
    refs: previewUrls.map((previewUrl) => ({ file: new File(['x'], 'r.png'), previewUrl, source: 'upload' as const })),
    prompts: [],
    activePromptId: '',
    model: '',
    size: '1024x1024',
    quality: 'auto',
    count: 1,
    updatedAt: 1,
});

describe('reviveProfile', () => {
    it('rebuilds preview URLs in place, so the store has nothing new to write', () => {
        const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock/new');
        const saved = profile(['blob:mock/stale']);
        const revived = reviveProfile(saved);
        expect(revived).toBe(saved);
        expect(saved.refs[0].previewUrl).toBe('blob:mock/new');
        create.mockRestore();
    });

    it('drops the base64 copy older builds saved, as a new object that gets saved once', () => {
        const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock/new');
        const saved = profile(['data:image/png;base64,aW1n']);
        const revived = reviveProfile(saved);
        expect(revived).not.toBe(saved);
        expect(revived.refs[0].previewUrl).toBe('blob:mock/new');
        expect(saved.refs[0].previewUrl).toBe('data:image/png;base64,aW1n');
        create.mockRestore();
    });
});


it('reserves only the internal ID and never overwrites edits on another pass', () => {
    const mine = createImageProfile({ ...profile([]), name: 'Default' });
    const build = vi.fn(() => ({ ...profile([]), id: DEFAULT_DRAWING_ID, name: 'Default' }));
    const view = renderHook(useImageProfiles);
    act(() => {
        ensureDefaultDrawing(build);
        updateImageProfile(DEFAULT_DRAWING_ID, { model: 'edited' });
        ensureDefaultDrawing(build);
        removeImageProfile(DEFAULT_DRAWING_ID);
    });
    expect(view.result.current).toHaveLength(2);
    expect(build).toHaveBeenCalledTimes(1);
    act(() => removeImageProfile(mine.id));
    expect(view.result.current).toMatchObject([{ id: DEFAULT_DRAWING_ID, model: 'edited' }]);
    view.unmount();
});

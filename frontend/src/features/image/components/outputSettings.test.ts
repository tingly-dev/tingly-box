import { expect, it } from 'vitest';
import { outputError } from './outputSettings';

it('checks GIF request limits independently from playback support', () => {
    const gif = { format: 'gif', frames: 2, durationMs: 20 } as const;
    expect(outputError(gif, false, false)).toBe('');
    expect(outputError({ ...gif, frames: 16, durationMs: 3000 }, false, false)).toBe('');
    for (const frames of [1, 2.5, 17]) expect(outputError({ ...gif, frames }, false, false)).toBeTruthy();
    for (const durationMs of [19, 20.5]) expect(outputError({ ...gif, durationMs }, false, false)).toBeTruthy();
    expect(outputError(gif, true, false)).toBeTruthy();
    expect(outputError(undefined, true, false)).toBe('');
});

it('requires an SVG author only when overriding reasoning effort', () => {
    expect(outputError({ format: 'svg' }, false, false)).toBe('');
    expect(outputError({ format: 'svg', effort: 'high', author: ' ' }, false, false)).toBeTruthy();
    expect(outputError({ format: 'svg', effort: 'high', author: 'model' }, false, false)).toBe('');
});

import { describe, expect, it } from 'vitest';
import { indexGif } from './gifFrames';

describe('GIF preview fallback', () => {
    const header = [...new TextEncoder().encode('GIF89a'), 2, 0, 1, 0, 128, 0, 0, 0, 0, 0, 255, 255, 255];
    const pixel = (x: number) => [44, x, 0, 0, 0, 1, 0, 1, 0, 0, 2, 2, 68, 1, 0];

    it('retains frame offsets and timing without leaking disposal into the next frame', () => {
        const data = new Uint8Array([
            ...header, 33, 249, 4, 8, 12, 0, 0, 0, ...pixel(1),
            33, 254, 1, 65, 0, ...pixel(0), 59,
        ]);
        const gif = indexGif(data.buffer);
        expect(gif).toMatchObject({ width: 2, height: 1, frames: [
            { x: 1, w: 1, delay: 120, disposal: 2 },
            { x: 0, w: 1, delay: 0, disposal: 0 },
        ] });
        expect(gif.frames[0].patch.type).toBe('image/gif');
    });

    it('rejects empty and truncated animations', () => {
        expect(() => indexGif(new Uint8Array([...header, 59]).buffer)).toThrow();
        expect(() => indexGif(new Uint8Array([...header, ...pixel(0).slice(0, -2)]).buffer)).toThrow();
    });
});

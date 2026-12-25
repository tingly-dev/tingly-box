// Native decoding composes partial frames and respects GIF disposal. Keep a single
// displayed frame, even for long animations, and release decoded frames promptly.
export interface GifFrames {
    count: number;
    draw: (index: number, canvas: HTMLCanvasElement) => Promise<number>;
    close: () => void;
}

export async function openGif(data: ArrayBuffer): Promise<GifFrames> {
    if (typeof ImageDecoder !== 'undefined' && await ImageDecoder.isTypeSupported('image/gif')) {
        const decoder = new ImageDecoder({ data, type: 'image/gif', preferAnimation: true });
        try {
            await decoder.tracks.ready;
            await decoder.completed;
            const count = decoder.tracks.selectedTrack?.frameCount;
            if (!count) throw new Error('GIF has no frames');
            return {
                count,
                async draw(index, canvas) {
                    const { image } = await decoder.decode({ frameIndex: index });
                    try {
                        resize(canvas, image.displayWidth, image.displayHeight);
                        const ctx = context(canvas);
                        ctx.clearRect(0, 0, canvas.width, canvas.height);
                        ctx.drawImage(image, 0, 0);
                        return (image.duration ?? 0) / 1000;
                    } finally {
                        image.close();
                    }
                },
                close: () => decoder.close(),
            };
        } catch (error) {
            decoder.close();
            throw error;
        }
    }
    return bitmapFrames(data);
}

function resize(canvas: HTMLCanvasElement, width: number, height: number) {
    if (canvas.width !== width) canvas.width = width;
    if (canvas.height !== height) canvas.height = height;
}

function context(canvas: HTMLCanvasElement) {
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('Canvas unavailable');
    return ctx;
}

// WebViews and HTTP origins without WebCodecs can still decode standalone GIFs.
// Index the GIF blocks and pass the compressed pixels and palettes unchanged to
// createImageBitmap. Each descriptor becomes a patch at its original offset.
export function indexGif(data: ArrayBuffer) {
    const view = new DataView(data);
    const byte = (i: number) => view.getUint8(i);
    const word = (i: number) => view.getUint16(i, true);
    const palette = (flags: number) => flags & 128 ? 6 << (flags & 7) : 0;
    if (byte(0) !== 71 || byte(1) !== 73 || byte(2) !== 70) throw new Error('Invalid GIF');
    const width = word(6);
    const height = word(8);
    const header = data.slice(0, 13 + palette(byte(10)));
    let pos = header.byteLength;
    let control = new ArrayBuffer(0);
    let disposal = 0;
    let delay = 0;
    const frames = [];
    const skipBlocks = () => {
        while (byte(pos)) pos += byte(pos) + 1;
        pos++;
    };
    while (pos < data.byteLength && byte(pos) !== 0x3b) {
        const start = pos;
        const tag = byte(pos++);
        if (tag === 0x21) {
            const type = byte(pos++);
            skipBlocks();
            if (type === 0xf9) {
                control = data.slice(start, pos);
                disposal = (byte(start + 3) >> 2) & 7;
                delay = word(start + 4) * 10;
            }
            continue;
        }
        if (tag !== 0x2c) throw new Error('Unknown GIF block');
        const x = word(pos);
        const y = word(pos + 2);
        const w = word(pos + 4);
        const h = word(pos + 6);
        pos += 10 + palette(byte(pos + 8)); // descriptor, local palette and LZW code size
        skipBlocks();
        const screen = header.slice(0);
        new Uint8Array(screen, 6, 4).set(new Uint8Array(data, start + 5, 4));
        const patch = new Blob([screen, control, new Uint8Array([0x2c, 0, 0, 0, 0]),
            new Uint8Array(data, start + 5, pos - start - 5), new Uint8Array([0x3b])], { type: 'image/gif' });
        frames.push({ patch, x, y, w, h, delay, disposal });
        control = new ArrayBuffer(0);
        disposal = delay = 0;
    }
    if (!frames.length) throw new Error('GIF has no frames');
    return { width, height, frames };
}

function bitmapFrames(data: ArrayBuffer): GifFrames {
    const { width, height, frames } = indexGif(data);
    const buffer = document.createElement('canvas');
    resize(buffer, width, height);
    const ctx = context(buffer);
    let current = -1;
    let closed = false;
    return {
        count: frames.length,
        async draw(index, canvas) {
            if (index <= current) {
                current = -1;
                ctx.clearRect(0, 0, width, height);
            }
            while (current < index && !closed) {
                const frame = frames[++current];
                const bitmap = await createImageBitmap(frame.patch);
                try {
                    if (closed) break;
                    // Restore-previous patches never alter the next frame's base.
                    if (frame.disposal !== 3) ctx.drawImage(bitmap, frame.x, frame.y);
                    if (index === current) {
                        resize(canvas, width, height);
                        const visible = context(canvas);
                        visible.clearRect(0, 0, width, height);
                        visible.drawImage(buffer, 0, 0);
                        if (frame.disposal === 3) visible.drawImage(bitmap, frame.x, frame.y);
                    }
                    if (frame.disposal === 2) ctx.clearRect(frame.x, frame.y, frame.w, frame.h);
                } finally {
                    bitmap.close();
                }
            }
            return frames[index].delay;
        },
        close() { closed = true; },
    };
}

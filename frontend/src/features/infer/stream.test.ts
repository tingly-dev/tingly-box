import { describe, expect, it } from 'vitest';
import { parseEvents, readEvents } from './stream';
import type { InferJobEvent } from './inferApi';

const ev = (seq: number, extra: Partial<InferJobEvent> = {}) => ({ seq, bytes_done: seq, bytes_total: 3, state: 'running', ...extra });
const frame = (e: object) => `id: ${(e as { seq: number }).seq}\ndata: ${JSON.stringify(e)}\n\n`;

describe('parseEvents', () => {
    it('keeps an unfinished event for the next chunk', () => {
        const whole = frame(ev(1)) + frame(ev(2));
        const cut = whole.length - 5;
        const first = parseEvents(whole.slice(0, cut));
        expect(first.events.map((e) => e.seq)).toEqual([1]);
        const second = parseEvents(first.rest + whole.slice(cut));
        expect(second.events.map((e) => e.seq)).toEqual([2]);
        expect(second.rest).toBe('');
    });

    it('skips malformed data and handles CRLF', () => {
        const { events } = parseEvents(`data: {nope\r\n\r\n${frame(ev(3)).replace(/\n/g, '\r\n')}`);
        expect(events.map((e) => e.seq)).toEqual([3]);
    });
});

describe('readEvents', () => {
    it('reads every event of a streamed body, the final one included', async () => {
        const text = frame(ev(1)) + frame(ev(2)) + frame(ev(3, { state: 'succeeded', final: true }));
        const enc = new TextEncoder();
        const body = new ReadableStream({
            start(c) {
                for (let i = 0; i < text.length; i += 7) c.enqueue(enc.encode(text.slice(i, i + 7)));
                c.close();
            },
        });
        const seen: InferJobEvent[] = [];
        await readEvents(new Response(body), (e) => seen.push(e));
        expect(seen.map((e) => e.seq)).toEqual([1, 2, 3]);
        expect(seen[2].final).toBe(true);
    });
});

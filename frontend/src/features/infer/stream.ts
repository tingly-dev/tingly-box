// Server-sent events of GET /api/v1/infer/jobs/{id}/events: `id: <seq>` then
// `data: <InferJobEvent json>`, blank line between events. The stream ends
// after the final event, when the switch goes off, or when the connection
// drops; a reader resumes with `?after=<last seq>`.
import type { InferJobEvent } from './inferApi';

/** Splits buffered text into complete events; returns the parsed events and the unfinished tail. */
export function parseEvents(buffer: string): { events: InferJobEvent[]; rest: string } {
    const events: InferJobEvent[] = [];
    const blocks = buffer.replace(/\r\n/g, '\n').split('\n\n');
    const rest = blocks.pop() ?? '';
    for (const block of blocks) {
        const data = block.split('\n')
            .filter((line) => line.startsWith('data:'))
            .map((line) => line.slice(5).trimStart())
            .join('\n');
        if (!data) continue;
        try {
            events.push(JSON.parse(data) as InferJobEvent);
        } catch {
            // A malformed event is skipped; the next one carries the totals again.
        }
    }
    return { events, rest };
}

/** Reads the event stream of a response, calling `onEvent` for each event until it ends. */
export async function readEvents(response: Response, onEvent: (event: InferJobEvent) => void): Promise<void> {
    if (!response.body) return;
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const parsed = parseEvents(buffer);
        buffer = parsed.rest;
        parsed.events.forEach(onEvent);
    }
    const tail = parseEvents(`${buffer}\n\n`);
    tail.events.forEach(onEvent);
}

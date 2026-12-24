// Both Projects servers emit LF-delimited SSE frames. Split after decoding
// so a network chunk may end anywhere, including inside a UTF-8 character.
export async function readFrames(res: Response, onFrame: (frame: string) => void): Promise<void> {
    if (!res.ok || !res.body) throw new Error(`${res.status} ${res.statusText}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    for (;;) {
        const { done, value } = await reader.read();
        if (done) return;
        buf += decoder.decode(value, { stream: true });
        let idx: number;
        while ((idx = buf.indexOf('\n\n')) >= 0) {
            onFrame(buf.slice(0, idx));
            buf = buf.slice(idx + 2);
        }
    }
}

export function readEventStream(res: Response, onData: (data: string) => void): Promise<void> {
    return readFrames(res, frame => {
        for (const line of frame.split('\n')) {
            if (line.startsWith('data: ')) onData(line.slice(6));
        }
    });
}

export const RETRY_MS = 2000;

// Retry each logical subscription independently. The always-on sidebar
// can opt into a longer backoff when the service keeps refusing it.
export function listenEvents<T>(
    send: typeof fetch, url: string, onEvent: (event: T) => void,
    onReopen?: () => void, maxRetry = RETRY_MS,
): () => void {
    let active: AbortController | undefined;
    let stopped = false;
    void (async () => {
        let retry = RETRY_MS;
        for (let attempt = 0; !stopped; attempt++) {
            active = new AbortController();
            const { signal } = active;
            try {
                const res = await send(url, { headers: { Accept: 'text/event-stream' }, signal });
                if (signal.aborted) return;
                if (res.ok) {
                    retry = RETRY_MS;
                    // Even a failed first attempt leaves a gap after the initial page read.
                    if (attempt) onReopen?.();
                }
                await readEventStream(res, data => {
                    let event: T;
                    try {
                        event = JSON.parse(data) as T;
                    } catch {
                        return;
                    }
                    onEvent(event);
                });
            } catch {
                // Offline or refused: retry below.
            } finally {
                // A failed callback can leave the transport open across retries.
                active.abort();
            }
            if (stopped) return;
            await new Promise(resolve => setTimeout(resolve, retry));
            retry = Math.min(retry * 2, maxRetry);
        }
    })();
    return () => {
        stopped = true;
        active?.abort();
    };
}

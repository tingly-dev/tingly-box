// A fetch that lets identical GETs share one network request while they are
// in flight.
//
// Several providers, hooks and pages each ask for the same list when they
// mount (providers, /config, the token, the claude status …), so a single
// page load used to send the same GET up to seven times. Callers keep asking
// independently — no shared store to wire up — and the transport folds the
// concurrent duplicates into one request.
//
// Deliberately not a cache: an entry lives only until its request settles,
// and any non-GET (a mutation) drops every entry, both when it starts and
// when it settles, so a read issued after a write never joins a read that
// began before the write landed. Each caller gets its own Response clone, so
// bodies are read (and mutated, e.g. sorted in place) independently.
//
// A POST can be a read (the provider-quota batch query takes its ids in a
// body). Those callers pass `{ readOnly: true }`: the request is neither
// coalesced nor allowed to drop reads cached before it, since nothing it
// touches is what those reads return.

import { reportResponse } from './authState';

const inflight = new Map<string, Promise<Response>>();

// Bumped whenever a mutation starts or settles. A cached read taken under an
// older epoch may predate a write and is never served (see readCache.ts).
let epoch = 0;
export const mutationEpoch = (): number => epoch;

export interface CoalescedOptions {
    /** A non-GET request that only reads: it does not invalidate cached reads. */
    readOnly?: boolean;
}

const keyOf = (url: string, headers: Headers): string =>
    `${url}\n${headers.get('Authorization') ?? ''}`;

// Rejects when the caller's own signal aborts, without cancelling the shared
// request the other callers are still waiting on.
const withCallerSignal = (shared: Promise<Response>, signal: AbortSignal | null | undefined): Promise<Response> => {
    if (!signal) return shared;
    if (signal.aborted) return Promise.reject(signal.reason);
    return new Promise<Response>((resolve, reject) => {
        const onAbort = () => reject(signal.reason);
        signal.addEventListener('abort', onAbort, { once: true });
        shared.then(resolve, reject).finally(() => signal.removeEventListener('abort', onAbort));
    });
};

// News arrived that a read in flight may not reflect (an event on a live
// stream): later asks must not join the reads already out, though nothing
// cached is wrong yet, so cached reads stay.
export const forgetInflight = (): void => {
    inflight.clear();
};

// A mutation is starting or has settled: reads in flight may predate it, so
// later asks must not join them, and cached reads are stale. For callers that
// send a write with their own fetch (projectsFetch).
export const noteMutation = (): void => {
    inflight.clear();
    epoch += 1;
};

// Lets authState notice a stale user token (see reportResponse).
const observe = (url: string, headers: Headers) => (res: Response): Response => {
    reportResponse(url, headers.get('Authorization'), res.status);
    return res;
};

export const coalescedFetch = (input: RequestInfo | URL, init?: RequestInit, opts: CoalescedOptions = {}): Promise<Response> => {
    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase();
    if (method !== 'GET') {
        // Not new Request(input, init): that would consume a stream body.
        const url = input instanceof Request ? input.url : String(input);
        const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined));
        if (opts.readOnly) return fetch(input, init).then(observe(url, headers));
        noteMutation();
        return fetch(input, init).then(observe(url, headers)).finally(noteMutation);
    }

    const request = new Request(input, init);

    const key = keyOf(request.url, request.headers);
    let shared = inflight.get(key);
    if (!shared) {
        // The shared request must outlive any one caller, so it does not carry
        // the first caller's signal.
        const started: Promise<Response> = fetch(request.url, {
            method: 'GET',
            headers: request.headers,
            credentials: request.credentials,
            cache: request.cache,
        }).then(observe(request.url, request.headers));
        shared = started;
        inflight.set(key, started);
        const forget = () => {
            if (inflight.get(key) === started) inflight.delete(key);
        };
        started.then(forget, forget);
    }
    return withCallerSignal(shared.then((res) => res.clone()), request.signal);
};

// For an openapi-fetch call that POSTs a read (`fetch: readOnlyFetch` in its
// options): the client hands over a Request, so the flag rides on the fetch.
export const readOnlyFetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> =>
    coalescedFetch(input, init, { readOnly: true });

// Install jobs, shared by every card that shows one and by the corner panel,
// and kept across navigation: one store for the app, one event stream per
// running job, resumed with `?after=<last seq>` when the connection drops
// (.design/infer-extension.md §0.1).
import { useSyncExternalStore } from 'react';
import { inferApi, inferErrorText, type InferJob, type InferJobEvent, type JobState } from './inferApi';
import { readEvents } from './stream';

export interface TrackedJob {
    job: InferJob;
    /** Smoothed download speed in bytes per second. */
    speed: number;
    /** Set once the user closed a finished job in the corner panel. */
    dismissed: boolean;
}

type Listener = () => void;

const RECONNECT_MS = 1000;
const MAX_FAILURES = 5;

/** Resolves once the tab is visible (at once when it already is) or the signal aborts. */
export function whenVisible(signal: AbortSignal): Promise<void> {
    if (typeof document === 'undefined' || !document.hidden || signal.aborted) return Promise.resolve();
    return new Promise((resolve) => {
        const done = () => {
            if (document.hidden && !signal.aborted) return;
            document.removeEventListener('visibilitychange', done);
            signal.removeEventListener('abort', done);
            resolve();
        };
        document.addEventListener('visibilitychange', done);
        signal.addEventListener('abort', done);
    });
}

export const isActive = (state?: string): boolean => state === 'queued' || state === 'running';

export class JobStore {
    private readonly jobs = new Map<string, TrackedJob>();
    private readonly streams = new Map<string, AbortController>();
    private readonly listeners = new Set<Listener>();
    private readonly finishListeners = new Set<(job: InferJob) => void>();
    private snapshot: TrackedJob[] = [];
    private loaded = false;

    constructor(private readonly api: typeof inferApi = inferApi) {}

    subscribe = (listener: Listener) => {
        this.listeners.add(listener);
        return () => { this.listeners.delete(listener); };
    };

    getSnapshot = () => this.snapshot;

    /** Called with each job that ends (the catalog refetches then). */
    onFinish(listener: (job: InferJob) => void) {
        this.finishListeners.add(listener);
        return () => { this.finishListeners.delete(listener); };
    }

    /**
     * Picks up the server's recent installs once (a reload mid-install): running
     * ones are followed; paused and failed ones only inform their cards
     * (Resume, Retry) and stay out of the corner panel.
     */
    async load() {
        if (this.loaded) return;
        this.loaded = true;
        try {
            for (const job of await this.api.jobs()) {
                if (isActive(job.state)) this.track(job);
                else if (job.state === 'canceled' || job.state === 'failed') this.track(job, true);
            }
        } catch {
            this.loaded = false;
        }
    }

    /** The latest tracked job of a catalog model. */
    byName(name: string): TrackedJob | undefined {
        let found: TrackedJob | undefined;
        for (const t of this.jobs.values()) {
            if (t.job.name === name && (!found || (t.job.started_at ?? '') >= (found.job.started_at ?? ''))) found = t;
        }
        return found;
    }

    /** Starts, resumes or retries installing a catalog model. */
    async install(name: string): Promise<InferJob> {
        const job = await this.api.install(name);
        for (const [id, t] of this.jobs) {
            if (t.job.name === name && id !== job.id && !isActive(t.job.state)) this.jobs.delete(id);
        }
        this.track(job);
        return job;
    }

    /** Pauses an install: the server cancels the job; fetched bytes stay, so Resume continues. */
    async pause(id: string) {
        const job = await this.api.pause(id);
        this.update(id, (t) => ({ ...t, job: { ...t.job, ...job }, speed: 0 }));
    }

    dismiss(id: string) {
        this.update(id, (t) => ({ ...t, dismissed: true }));
    }

    track(job: InferJob, dismissed = false) {
        if (!job.id) return;
        const prev = this.jobs.get(job.id);
        this.jobs.set(job.id, { job, speed: prev?.speed ?? 0, dismissed });
        this.emit();
        if (isActive(job.state) && !this.streams.has(job.id)) void this.follow(job.id);
    }

    private async follow(id: string) {
        const ctrl = new AbortController();
        this.streams.set(id, ctrl);
        let after = 0;
        let failures = 0;
        let lastAt = Date.now();
        let lastBytes = this.jobs.get(id)?.job.bytes_done ?? 0;
        try {
            while (!ctrl.signal.aborted) {
                let final = false;
                try {
                    const res = await this.api.events(id, after, ctrl.signal);
                    if (!res.ok) throw new Error(`events: ${res.status}`);
                    await readEvents(res, (ev) => {
                        after = Math.max(after, ev.seq ?? 0);
                        failures = 0;
                        const now = Date.now();
                        const dt = (now - lastAt) / 1000;
                        const done = ev.bytes_done ?? 0;
                        let sample: number | undefined;
                        if (dt >= 0.25 && done >= lastBytes) {
                            sample = (done - lastBytes) / dt;
                            lastAt = now;
                            lastBytes = done;
                        }
                        this.apply(id, ev, sample);
                        if (ev.final) final = true;
                    });
                } catch {
                    if (ctrl.signal.aborted) return;
                }
                if (final) return;
                // The stream ended without a final event: ask where the job stands.
                try {
                    const job = await this.api.job(id);
                    this.update(id, (t) => ({ ...t, job }));
                    if (!isActive(job.state)) { this.finished(id); return; }
                } catch (err) {
                    if (++failures >= MAX_FAILURES) {
                        this.update(id, (t) => ({ ...t, job: { ...t.job, state: 'failed', error: { code: 'network', message: inferErrorText(err) } } }));
                        this.finished(id);
                        return;
                    }
                }
                await new Promise((r) => setTimeout(r, RECONNECT_MS));
                // Like the app's other periodic reads, do not retry from a
                // hidden tab; pick the stream up again when it is shown.
                await whenVisible(ctrl.signal);
            }
        } finally {
            this.streams.delete(id);
        }
    }

    private apply(id: string, ev: InferJobEvent, sample?: number) {
        this.update(id, (t) => ({
            ...t,
            speed: sample === undefined ? t.speed : (t.speed ? t.speed * 0.6 + sample * 0.4 : sample),
            job: {
                ...t.job,
                state: (ev.state as JobState | undefined) ?? t.job.state,
                bytes_done: ev.bytes_done ?? t.job.bytes_done,
                bytes_total: ev.bytes_total || t.job.bytes_total,
                error: ev.error ?? (ev.final ? undefined : t.job.error),
            },
        }));
        if (ev.final) this.finished(id);
    }

    private finished(id: string) {
        this.update(id, (t) => ({ ...t, speed: 0 }));
        const t = this.jobs.get(id);
        if (t) this.finishListeners.forEach((l) => l(t.job));
    }

    private update(id: string, fn: (t: TrackedJob) => TrackedJob) {
        const t = this.jobs.get(id);
        if (!t) return;
        this.jobs.set(id, fn(t));
        this.emit();
    }

    private emit() {
        this.snapshot = [...this.jobs.values()];
        this.listeners.forEach((l) => l());
    }

    /** Stops every stream (tests). */
    close() {
        this.streams.forEach((c) => c.abort());
        this.streams.clear();
    }
}

/** The app's job store. */
export const inferJobs = new JobStore();

export function useInferJobs(store: JobStore = inferJobs): TrackedJob[] {
    return useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
}

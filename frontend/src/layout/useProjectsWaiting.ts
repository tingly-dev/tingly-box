import { useEffect, useState } from 'react';
import { PROJECTS_CHANGED_EVENT, waitingByProject, waitingOf } from '@/services/projectsApi';
import { subscribeProjectsEvents, type ProjectsStreamEvent } from '@/services/projectsEvents';

// The stream keeps the dot current; this only catches what it may have dropped.
export const SAFETY_MS = 5 * 60_000;
export const RELOAD_DEBOUNCE_MS = 300;

/**
 * Whether a thread of a project or a working folder waits on the user, for
 * the dot on the rail's Projects item. Reads the project list once (folders
 * included; it carries waiting counts) and then follows the all-projects
 * event stream: a thread event carries its project's counts after the
 * change, a project event says when one is archived. The list is read again
 * only when an event names a project it does not have, after a reconnect,
 * when the Projects pages report a change, when the tab comes back, and on a
 * slow safety poll.
 */
export function useProjectsWaiting(enabled: boolean): boolean {
    const [waiting, setWaiting] = useState(false);

    useEffect(() => {
        if (!enabled) return;
        let counts: Map<string, number> | null = null;
        let ctrl: AbortController | undefined;
        let timer: number | undefined;
        const show = () => setWaiting([...(counts?.values() ?? [])].some((n) => n > 0));
        const load = () => {
            if (document.visibilityState === 'hidden') return;
            ctrl?.abort();
            const mine = new AbortController();
            ctrl = mine;
            waitingByProject(mine.signal)
                .then((m) => {
                    counts = m;
                    show();
                })
                .catch(() => {
                    // Unreachable or aborted: keep what the dot showed.
                })
                .finally(() => {
                    if (ctrl === mine) ctrl = undefined;
                });
        };
        const loadSoon = () => {
            window.clearTimeout(timer);
            timer = window.setTimeout(load, RELOAD_DEBOUNCE_MS);
        };
        const onEvent = (ev: ProjectsStreamEvent) => {
            // A read on its way may predate the event: read again after it.
            if (!counts || ctrl) {
                if (ev.type === 'thread' || ev.type === 'project') loadSoon();
                return;
            }
            if (ev.type === 'thread') {
                if (!ev.threads || !counts.has(ev.project_id)) return loadSoon();
                counts.set(ev.project_id, waitingOf(ev.threads));
                show();
            } else if (ev.type === 'project') {
                const d = ev.data as { id?: string; archived_at?: string | null } | null;
                // A memory change ({memory}) names no project row.
                if (!d?.id) return;
                if (d.archived_at) {
                    if (counts.delete(d.id)) show();
                } else if (!counts.has(d.id)) {
                    loadSoon();
                }
            }
        };
        const onVisible = () => {
            if (document.visibilityState === 'visible') loadSoon();
        };
        load();
        const leave = subscribeProjectsEvents(onEvent, load);
        const safety = window.setInterval(load, SAFETY_MS);
        window.addEventListener(PROJECTS_CHANGED_EVENT, loadSoon);
        document.addEventListener('visibilitychange', onVisible);
        return () => {
            ctrl?.abort();
            leave();
            window.clearTimeout(timer);
            window.clearInterval(safety);
            window.removeEventListener(PROJECTS_CHANGED_EVENT, loadSoon);
            document.removeEventListener('visibilitychange', onVisible);
        };
    }, [enabled]);

    return enabled && waiting;
}

import { useSyncExternalStore } from 'react';

export const kinds = ['design', 'slides', 'design-system', 'dashboard', 'docs', 'motion'] as const;
export type Kind = typeof kinds[number];
export type Project = { name: string; title: string; kind: Kind; updatedAt?: string | null };
let projects: Project[] = [];
const subscribers = new Set<() => void>();
function subscribe(update: () => void) {
    subscribers.add(update);
    return () => { subscribers.delete(update); };
}
export function setDesignProjects(next: Project[]) {
    projects = [...next].sort((a, b) => (b.updatedAt ?? '').localeCompare(a.updatedAt ?? ''));
    subscribers.forEach(update => update());
}
export function useDesignProjects() {
    return useSyncExternalStore(subscribe, () => projects);
}

import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { useSyncExternalStore } from 'react';

export const kinds = ['design', 'slides', 'design-system', 'dashboard', 'docs', 'motion'] as const;
export type Kind = typeof kinds[number];
type Card = Awaited<ReturnType<DesignClient['projects']>>[number];
export type Project = Pick<Card, 'name' | 'title' | 'kind'> & Partial<Pick<Card, 'updatedAt' | 'preview'>>;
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

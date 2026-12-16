// Which Projects backend a subtree talks to (.design/remote-hosts.md D13).
// Kept apart from ./index so a test's vi.mock of the client module still
// reaches the pages through the local backend below.
import { createContext, useContext, type ReactNode } from 'react';
import { api, apiFetch, type ProjectsApi } from './index';

const Ctx = createContext<ProjectsApi | null>(null);

/** Scopes the pages below to one backend; without it they use this box's. */
export function ApiScopeProvider({ value, children }: { value: ProjectsApi; children: ReactNode }) {
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/**
 * This box's own backend. Getters, read when used: a test that mocks only
 * `apiFetch` does not have to define `api` too.
 */
export const localApi: ProjectsApi = {
    key: 'local',
    get api() {
        return api;
    },
    get apiFetch() {
        return apiFetch;
    },
};

/** The backend this component's requests go to. */
export function useApi(): ProjectsApi {
    return useContext(Ctx) ?? localApi;
}

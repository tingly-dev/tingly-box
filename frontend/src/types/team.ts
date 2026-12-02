export interface Team {
    id: string;
    name: string;
    slug: string;
    enabled: boolean;
    is_default: boolean;
    created_at: string;
    updated_at: string;
    /** Granted capability keys; unknown future keys may appear here. Absent
     *  on responses from a server that predates team permissions. */
    permissions?: string[];
}

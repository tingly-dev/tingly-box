export interface Team {
    id: string;
    name: string;
    slug: string;
    enabled: boolean;
    is_default: boolean;
    created_at: string;
    updated_at: string;
    /**
     * Set on a remote host's Team (.design/team-remote-hosts.md G3): its id is
     * `<host>~<id>` and every call on it goes to that host.
     */
    origin?: TeamOrigin;
    /** A chosen remote Team the host does not list now. */
    missing?: boolean;
}

export interface TeamOrigin {
    host_id: string;
    host_name: string;
    state: string;
}

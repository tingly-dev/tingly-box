// Projects on other machines (Tingly Box's remote hosts, .design/remote-hosts.md
// D14). The server gives a remote host's entity the id `<host>~<id>` and
// dispatches by it, so the pages need nothing else to reach it: these helpers
// only say which machine an id is on, for the few calls that name no entity
// (`onHost` in ../client) and for grouping.

const HOST_ID = /^([A-Za-z0-9_-]{1,64})~./;

/** The remote host an id belongs to; undefined for this machine's. */
export function hostOf(id: string | null | undefined): string | undefined {
    return id ? HOST_ID.exec(id)?.[1] : undefined;
}

/** Automatic reads may use an open tunnel without starting or renewing it. */
export function backgroundHeaders(id: string) {
    return hostOf(id) ? { 'X-Projects-Background': '1' } : undefined;
}

/** Where a merged list's entry comes from; absent for this machine's. */
export interface Origin {
    host_id: string;
    host_name: string;
    /** The host's connection state ("online", "connecting", …). */
    state: string;
}

/** A list entry the server merged in from a remote host. */
export function originOf(entry: object): Origin | undefined {
    return (entry as { origin?: Origin }).origin;
}

/** The entry is this machine's own. */
export const isLocal = (entry: object): boolean => !originOf(entry);

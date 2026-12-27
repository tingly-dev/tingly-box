/** Remote hosts over SSH: the read-only side of .design/remote-hosts.md. */

export type RemoteState =
    | 'disabled'
    | 'idle'
    | 'connecting'
    | 'online'
    | 'reconnecting'
    | 'needs_trust'
    | 'auth_failed'
    | 'host_key_changed'
    | 'error';

export interface RemoteHostStatus {
    id: string;
    name: string;
    enabled: boolean;
    state: RemoteState;
    error?: string;
    fingerprint?: string;
    trusted_fingerprint?: string;
    version?: string;
    ssh: string;
    remote: string;
    ssh_host: string;
    ssh_port: number;
    ssh_user: string;
    ssh_auth: RemoteAuth;
    identity_file?: string;
    known_hosts_file?: string;
    ssh_config_host?: string;
    ssh_config_file?: string;
    /** SOCKS5 proxy for the first SSH hop, without its password. */
    proxy_url?: string;
    endpoint: string;
    /** "user@host:port" the alias last resolved to, and its jump host. */
    resolved?: string;
    jump?: string;
    has_token: boolean;
    has_password: boolean;
    has_passphrase: boolean;
    has_proxy_password: boolean;
    /** The projects the user chose to show in this Workspace (a local list). */
    projects: RemoteProjectRef[];
    /** The host's Teams shown in this box's Team section (a local list). */
    teams?: RemoteTeamRef[];
    /** Where Team members reach the host's /tingly/team (optional). */
    team_base_url?: string;
}

/** One chosen remote Team; name and slug are the last the host reported. */
export interface RemoteTeamRef {
    id: string;
    name: string;
    slug: string;
    is_default?: boolean;
}

/** One chosen remote project. The name is the last the remote reported, shown
 *  while the host is offline; nothing else is copied. */
export interface RemoteProjectRef {
    id: string;
    name: string;
    type?: 'project' | 'folder';
    /** A folder's path on the remote: its page opens there. */
    path?: string;
}

export type RemoteAuth = 'agent' | 'key' | 'password';

export interface RemoteSSH {
    host: string;
    port: number;
    user: string;
    auth: RemoteAuth;
    identity_file?: string;
    known_hosts_file?: string;
    /** A Host alias from the local ~/.ssh/config; resolved at connect time. */
    ssh_config_host?: string;
    ssh_config_file?: string;
    /** socks5://[user@]host[:port]; the password goes in proxy_password. */
    proxy_url?: string;
}

/** One alias of the local OpenSSH client config, as the picker lists it. */
export interface RemoteSSHConfigHost {
    alias: string;
    host_name?: string;
    user?: string;
    port?: number;
    proxy_jump?: string;
    error?: string;
    warnings?: string[];
}

export interface RemoteSSHConfigList {
    path: string;
    hosts: RemoteSSHConfigHost[];
    warnings?: string[];
}

export interface RemoteEndpoint {
    scheme?: string;
    endpoint?: string;
}

export interface RemoteHostInput {
    name?: string;
    enabled?: boolean;
    ssh: RemoteSSH;
    remote?: RemoteEndpoint;
    /** Where Team members reach the host; '' clears it. */
    team_base_url?: string;
    token?: string;
    key_passphrase?: string;
    password?: string;
    proxy_password?: string;
}

export interface RemoteTestResult {
    state: RemoteState;
    fingerprint?: string;
    trusted_fingerprint?: string;
    fingerprint_matches?: boolean;
    version?: string;
    error?: string;
    project_count?: number;
}

export interface RemoteThreadCounts {
    working: number;
    waiting: number;
    failed: number;
    ready: number;
    idle: number;
    resolved: number;
}

export interface RemoteProject {
    id: string;
    type: 'project' | 'folder';
    name: string;
    path?: string;
    goal?: string;
    threads?: RemoteThreadCounts;
}

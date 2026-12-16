// Where a remote host lives: its pages in this app, and its Projects API
// behind this box's proxy (.design/remote-hosts.md D4, D13).

/** The host's page; its Projects pages sit under it. */
export const remoteHostPath = (hostId: string) => `/remote-hosts/${encodeURIComponent(hostId)}`;

/** Prefix that turns the remote's own `/api/v1/…` path into this box's proxy route. */
export const remoteProjectsPrefix = (hostId: string) => `/api/v1/remote-hosts/${encodeURIComponent(hostId)}/proxy`;

/** A remote host's Projects page (a project or a folder), not the host page itself. */
export const isRemoteProjectsPath = (pathname: string) => /^\/remote-hosts\/[^/]+\/(projects\/[^/]+|folder)\/?$/.test(pathname);

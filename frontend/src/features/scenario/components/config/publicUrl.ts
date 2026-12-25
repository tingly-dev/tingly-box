// Cursor and Amp call the gateway from their own cloud servers, never from the
// app on the user's machine, so a localhost, private-network or plain-HTTP
// URL is unreachable from there. A frontend heuristic only: the user can still
// paste any URL; the dialog just explains up front why it would not connect.
// See .design/cursor.md and .design/amp.md.
export const looksUnreachableFromCloud = (url: string): boolean => {
    try {
        const { hostname, protocol } = new URL(url);
        if (protocol !== 'https:') return true;
        if (hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '::1' || hostname === '[::1]') return true;
        if (/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(hostname)) return true;
        return false;
    } catch {
        return true;
    }
};

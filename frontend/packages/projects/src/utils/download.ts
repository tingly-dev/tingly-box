import { apiFetch } from '../client';

/**
 * How downloads leave the page. A file is saved through a plain link
 * (`<a href download>`), so the browser streams it to disk from the first
 * byte and names it from the server's Content-Disposition, instead of
 * fetching it into memory first (nothing shows until the last byte, and a
 * big file may never finish). A host whose requests carry an Authorization
 * header makes the link with `link` (a short-lived signed URL); a host that
 * cannot follow links (the desktop WebView has no download handling) returns
 * null there and saves the fetched blob with `saveBlob`.
 */
export interface DownloadHost {
    /** A URL the browser can follow without the host's headers, or null to fetch the file instead. Undefined: `url` itself works (no host auth). */
    link?: (url: string) => Promise<string | null>;
    /** Saves a fetched file; by default a download link on a blob URL. */
    saveBlob?: (blob: Blob, filename: string) => void;
}

let downloadHost: DownloadHost = {};

export function setDownloadHost(h: DownloadHost | undefined) {
    downloadHost = h ?? {};
}

const clickLink = (href: string, filename: string) => {
    const a = document.createElement('a');
    a.href = href;
    // The server's Content-Disposition names the file too (and wins for a
    // cross-origin link, where the attribute is ignored).
    a.download = filename;
    a.rel = 'noopener';
    document.body.appendChild(a);
    a.click();
    a.remove();
};

const saveBlobViaLink = (blob: Blob, filename: string) => {
    const blobUrl = URL.createObjectURL(blob);
    clickLink(blobUrl, filename);
    setTimeout(() => URL.revokeObjectURL(blobUrl), 0);
};

const errorOf = async (res: Response) => ((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText;

/**
 * Asks for the file's first byte and stops there, so a refusal (missing
 * file, a folder too big to zip) is the server's own message in a toast,
 * not a failed or JSON-filled download.
 */
async function preflight(url: string) {
    const ctl = new AbortController();
    const res = await apiFetch(url, { headers: { Range: 'bytes=0-0' }, signal: ctl.signal });
    if (!res.ok) throw new Error(await errorOf(res));
    ctl.abort();
}

/**
 * Saves the file at `url` (a Projects download route) as `filename`; a
 * refusal (the server's own message) reaches `onError`.
 */
export async function saveFile(url: string, filename: string, onError?: (message: string) => void) {
    try {
        const { link, saveBlob = saveBlobViaLink } = downloadHost;
        const [href] = await Promise.all([link ? link(url) : Promise.resolve(url), preflight(url)]);
        if (href) {
            clickLink(href, filename);
            return;
        }
        const res = await apiFetch(url);
        if (!res.ok) throw new Error(await errorOf(res));
        saveBlob(await res.blob(), filename);
    } catch (e) {
        onError?.((e as Error).message);
    }
}

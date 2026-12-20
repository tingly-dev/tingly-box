import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setApiFetch } from '../client';
import { saveFile, setDownloadHost } from './download';

/** The anchors clicked, as the browser would see them. */
let clicked: { href: string; download: string }[] = [];
let fetched: { url: string; range: string | null }[] = [];

const ok = () => new Response('x', { status: 206 });

beforeEach(() => {
    clicked = [];
    fetched = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
        clicked.push({ href: this.getAttribute('href') ?? '', download: this.download });
    });
    URL.createObjectURL = vi.fn(() => 'blob:http://x/3f1c-uuid');
    URL.revokeObjectURL = vi.fn();
});

afterEach(() => {
    setDownloadHost(undefined);
    setApiFetch(undefined);
    vi.restoreAllMocks();
});

const serve = (respond: (url: string) => Response) => setApiFetch((async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    fetched.push({ url, range: new Headers(init?.headers).get('Range') });
    return respond(url);
}) as typeof fetch);

const src = '/api/v1/projects/p1/library/file?path=outputs%2F%E5%AD%A3%E5%BA%A6%E6%8A%A5%E5%91%8A.pdf';

describe('saveFile', () => {
    it('follows a signed link, so the browser streams the file and names it, without reading it into memory', async () => {
        serve(ok);
        const link = vi.fn(async (url: string) => `${url}&dl_exp=1&dl_sig=s`);
        setDownloadHost({ link });
        await saveFile(src, '季度报告.pdf');
        expect(link).toHaveBeenCalledWith(src);
        expect(clicked).toEqual([{ href: `${src}&dl_exp=1&dl_sig=s`, download: '季度报告.pdf' }]);
        // Only the first byte is asked for, to surface a refusal; no blob.
        expect(fetched).toEqual([{ url: src, range: 'bytes=0-0' }]);
        expect(URL.createObjectURL).not.toHaveBeenCalled();
    });

    it('follows the file\'s own URL when the host needs no link (no host auth)', async () => {
        serve(ok);
        await saveFile(src, 'report.pdf');
        expect(clicked).toEqual([{ href: src, download: 'report.pdf' }]);
        expect(URL.createObjectURL).not.toHaveBeenCalled();
    });

    it('shows the server\'s refusal and starts no download', async () => {
        serve(() => new Response(JSON.stringify({ error: 'this folder has more than 200 files' }), { status: 413, headers: { 'Content-Type': 'application/json' } }));
        setDownloadHost({ link: async (u) => u });
        const onError = vi.fn();
        await saveFile('/api/v1/projects/p1/library/archive?path=big', 'big.zip', onError);
        expect(onError).toHaveBeenCalledWith('this folder has more than 200 files');
        expect(clicked).toEqual([]);
    });

    it('hands the fetched file to the host under its name where links cannot be followed (desktop)', async () => {
        serve(() => new Response('pdf'));
        const saveBlob = vi.fn();
        setDownloadHost({ link: async () => null, saveBlob });
        await saveFile(src, '季度报告.pdf');
        expect(saveBlob).toHaveBeenCalledTimes(1);
        expect(saveBlob.mock.calls[0][1]).toBe('季度报告.pdf');
        expect(clicked).toEqual([]);
    });
});

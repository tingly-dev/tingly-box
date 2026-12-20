import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Alert, Box, Button, CircularProgress, Dialog, DialogContent, IconButton, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { apiFetch } from '../../client';
import { ChevronLeft, ChevronRight, Close, Download } from '../icons';
import { CodeBlock, Markdown } from '../Markdown';
import { formatBytes } from '../../utils/format';

export interface PreviewFile {
    path: string;
    name: string;
    size: number;
    /** Why the server does not serve this file (project files: a secret or app data); the preview says so instead of fetching it. */
    blocked?: string;
}

/** Largest file fetched for a preview; above it only the download is offered. */
export const PREVIEW_LIMIT = { image: 25 * 1024 * 1024, pdf: 25 * 1024 * 1024, text: 512 * 1024, code: 512 * 1024 };

/** Above this a code file is shown as plain text: highlighting it would stall the page. */
export const HIGHLIGHT_LIMIT = 200 * 1024;

// The previewable types are an allowlist. Raster images only: SVG is a
// document that can carry script and external references, so it is shown as
// its source, like HTML. Text is limited to formats that are plain text by
// nature; code is highlighted as React text (prism), never as markup.
const IMAGE_TYPES: Record<string, string> = {
    png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp',
};
const TEXT = new Set(['md', 'markdown', 'txt', 'log', 'csv', 'tsv', 'rst', 'adoc', 'example', 'sample']);
/** A code file's extension and the highlighter's name for its language. */
const CODE: Record<string, string> = {
    go: 'go', mod: 'go', ts: 'tsx', tsx: 'tsx', js: 'jsx', jsx: 'jsx', mjs: 'jsx', cjs: 'jsx', json: 'json', jsonc: 'json',
    py: 'python', rb: 'ruby', rs: 'rust', java: 'java', kt: 'kotlin', kts: 'kotlin', swift: 'swift', c: 'c', h: 'c',
    cc: 'cpp', cpp: 'cpp', hpp: 'cpp', cs: 'csharp', php: 'php', sh: 'bash', bash: 'bash', zsh: 'bash', sql: 'sql',
    html: 'markup', htm: 'markup', xml: 'markup', svg: 'markup', vue: 'markup', css: 'css', scss: 'scss', less: 'less',
    yaml: 'yaml', yml: 'yaml', toml: 'toml', ini: 'ini', graphql: 'graphql', proto: 'protobuf', diff: 'diff', patch: 'diff',
    lua: 'lua', dart: 'dart', r: 'r', scala: 'scala', ex: 'elixir', exs: 'elixir', zig: 'zig',
};
/** Files without an extension that are text by name. */
const TEXT_NAMES = new Set(['readme', 'license', 'licence', 'notice', 'authors', 'changelog', 'codeowners', '.gitignore', '.gitattributes', '.dockerignore', '.editorconfig', '.prettierrc', '.nvmrc', 'go.sum']);
const CODE_NAMES: Record<string, string> = { dockerfile: 'docker', makefile: 'makefile', taskfile: 'yaml', jenkinsfile: 'groovy' };

const extOf = (name: string) => {
    const i = name.lastIndexOf('.');
    return i > 0 ? name.slice(i + 1).toLowerCase() : '';
};

/** Whether a text file is shown rendered; the other text types stay plain text. */
export const isMarkdown = (name: string) => ['md', 'markdown'].includes(extOf(name));

/** The highlighter's language for a code file, '' for any other. */
export const codeLanguage = (name: string): string => CODE[extOf(name)] ?? CODE_NAMES[name.toLowerCase()] ?? '';

export type PreviewKind = 'image' | 'pdf' | 'text' | 'code';

/** What a file previews as, or null when the preview can only offer the download. */
export function previewKind(name: string): PreviewKind | null {
    const ext = extOf(name);
    if (ext in IMAGE_TYPES) return 'image';
    if (ext === 'pdf') return 'pdf';
    if (codeLanguage(name)) return 'code';
    return TEXT.has(ext) || TEXT_NAMES.has(name.toLowerCase()) ? 'text' : null;
}

const ascii = (b: Uint8Array, at: number, s: string) => [...s].every((c, i) => b[at + i] === c.charCodeAt(0));

/** Whether the file's first bytes are the image format its extension claims. */
export function sniffImage(head: Uint8Array, ext: string): boolean {
    switch (ext) {
        case 'png': return head[0] === 0x89 && ascii(head, 1, 'PNG\r\n') && head[6] === 0x1a && head[7] === 0x0a;
        case 'jpg': case 'jpeg': return head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff;
        case 'gif': return ascii(head, 0, 'GIF87a') || ascii(head, 0, 'GIF89a');
        case 'webp': return ascii(head, 0, 'RIFF') && ascii(head, 8, 'WEBP');
        default: return false;
    }
}

const NO_SIBLINGS: PreviewFile[] = [];

type Body = { state: 'loading' } | { state: 'error'; message: string } | { state: 'image'; url: string } | { state: 'pdf'; url: string }
    | { state: 'text'; text: string; markdown: boolean } | { state: 'code'; text: string; language: string }
    | { state: 'large' } | { state: 'unsupported' } | { state: 'blocked' };

/** Thrown when the bytes are not what the name says (binary "text", an image that is not one). */
class NotPreviewable extends Error {}

/** Throws the server's own message (`{"error": …}`) for a refused response. */
export async function throwIfNotOk(res: Response) {
    if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
}

/** Fetches a file through the host's authentication and saves it under `filename`; a refusal (the server's own message) reaches `onError`. */
export async function saveFile(url: string, filename: string, onError?: (message: string) => void) {
    try {
        const res = await apiFetch(url);
        await throwIfNotOk(res);
        const blobUrl = URL.createObjectURL(await res.blob());
        const a = document.createElement('a');
        a.href = blobUrl;
        a.download = filename;
        a.click();
        setTimeout(() => URL.revokeObjectURL(blobUrl), 0);
    } catch (e) {
        onError?.((e as Error).message);
    }
}

/**
 * The shared preview of one file. Every file opens here, previewable or not,
 * so a click never downloads by itself: an image, a PDF (the browser's own
 * viewer, from a blob checked to start as a PDF), a Markdown file rendered
 * like a conversation reply (safe mode: no HTML, no remote images, only
 * http/https/mailto links), a code file highlighted as React text (HTML and
 * SVG included: they are shown as their source, never as markup), or another
 * text file as plain text. A file of any other kind, too large, or not what
 * its name says shows a short note with Download beside the same buttons as
 * the header (Download, the caller's ⋯ menu). The library, the project files
 * and chat attachments all open it, so a kind previewable here previews the
 * same way everywhere. With `siblings` (the images among the file's
 * neighbours, in order) an image preview steps through them with
 * Left/Right/Up/Down or the header buttons, stopping at the first and last.
 * The bytes come through `apiFetch` from `srcOf` (by default the library file
 * endpoint, so the host's authentication and the endpoint's path checks
 * apply). An image is shown through `<img>` from a blob typed by its
 * extension, after its first bytes are checked to be that format, so a file
 * that only has an image name is never handed to the browser.
 */
export function LibraryPreview({ projectId, srcOf, file, siblings = NO_SIBLINGS, onClose, onDownload, onNavigate, actions }: {
    /** The library the default `srcOf` reads from; omitted when `srcOf` brings its own source. */
    projectId?: string;
    /** Where a file's bytes come from; by default the project's library, so a chat attachment passes its thread's endpoint. */
    srcOf?: (path: string) => string;
    file: PreviewFile | null;
    siblings?: PreviewFile[];
    onClose: () => void;
    onDownload: (path: string) => void;
    onNavigate?: (file: PreviewFile) => void;
    /** More controls for the shown file, after Download (a sent file's ⋯ menu). */
    actions?: (file: PreviewFile) => ReactNode;
}) {
    const { t } = useTranslation('projects');
    // The file stays in the dialog while it fades out.
    const [shown, setShown] = useState<PreviewFile | null>(file);
    if (file && file.path !== shown?.path) setShown(file);
    const kind = shown ? previewKind(shown.name) : null;
    const tooLarge = !!shown && !!kind && shown.size > PREVIEW_LIMIT[kind];
    const blocked = !!shown?.blocked;
    const [body, setBody] = useState<Body>({ state: 'loading' });
    const paper = useRef<HTMLDivElement>(null);
    const index = shown && kind === 'image' ? siblings.findIndex((x) => x.path === shown.path) : -1;
    const nav = index >= 0 && siblings.length > 1 && !!onNavigate;
    const go = (to: number) => { if (nav && to >= 0 && to < siblings.length) onNavigate(siblings[to]); };

    const onKeyDown = (e: KeyboardEvent) => {
        if (!nav || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
        const step = e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : 0;
        if (!step) return;
        e.preventDefault();
        go(index + step);
    };

    // Stepping onto the first or last image disables the button that was just used;
    // keep the focus in the dialog so the arrow keys and Esc still reach it.
    useEffect(() => {
        const active = document.activeElement as HTMLButtonElement | null;
        if (shown && paper.current && (!paper.current.contains(active) || active?.disabled)) paper.current.focus();
    }, [shown, index]);

    // Where the bytes come from: the library file endpoint unless the caller brings its own.
    const src = useCallback((path: string) => (srcOf ?? ((p: string) => `/api/v1/projects/${projectId ?? ''}/library/file?path=${encodeURIComponent(p)}`))(path), [projectId, srcOf]);

    useEffect(() => {
        if (!shown) return;
        if (blocked) { setBody({ state: 'blocked' }); return; }
        if (!kind) { setBody({ state: 'unsupported' }); return; }
        if (tooLarge) { setBody({ state: 'large' }); return; }
        setBody({ state: 'loading' });
        let live = true;
        let url = '';
        (async (): Promise<Body> => {
            const res = await apiFetch(src(shown.path));
            await throwIfNotOk(res);
            if (kind === 'text' || kind === 'code') {
                // Not UTF-8 (a .ts video, a binary .mod) is not text to show.
                let text: string;
                try { text = new TextDecoder('utf-8', { fatal: true }).decode(await res.arrayBuffer()); } catch { throw new NotPreviewable(); }
                if (text.includes('\u0000')) throw new NotPreviewable();
                if (kind === 'code') return { state: 'code', text, language: codeLanguage(shown.name) };
                return { state: 'text', text, markdown: isMarkdown(shown.name) };
            }
            const blob = await res.blob();
            const head = new Uint8Array(await blob.slice(0, 16).arrayBuffer());
            if (kind === 'pdf') {
                if (!ascii(head, 0, '%PDF-')) throw new NotPreviewable();
                url = URL.createObjectURL(blob.slice(0, blob.size, 'application/pdf'));
                return { state: 'pdf', url };
            }
            const ext = extOf(shown.name);
            if (!sniffImage(head, ext)) throw new NotPreviewable();
            url = URL.createObjectURL(blob.slice(0, blob.size, IMAGE_TYPES[ext]));
            return { state: 'image', url };
        })().then(
            (b) => { if (live) setBody(b); else if (url) URL.revokeObjectURL(url); },
            (e: Error) => { if (live) setBody(e instanceof NotPreviewable ? { state: 'unsupported' } : { state: 'error', message: e.message }); },
        );
        return () => {
            live = false;
            if (url) URL.revokeObjectURL(url);
        };
    }, [src, shown, kind, tooLarge, blocked]);

    // A note in place of the file, with the header's own buttons under it (less Close).
    const note = (text: string, offerDownload = true) => shown && (
        <Box sx={{ textAlign: 'center', color: 'text.secondary' }}>
            <Typography variant="body2" sx={{ mb: offerDownload ? 1.5 : 0 }}>{text}</Typography>
            {offerDownload && (
                <Box sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}>
                    <Button variant="outlined" size="small" startIcon={<Download />} onClick={() => onDownload(shown.path)}>{t('library.download')}</Button>
                    {actions?.(shown)}
                </Box>
            )}
        </Box>
    );

    return (
        <Dialog open={!!file} onClose={onClose} maxWidth="lg" fullWidth aria-labelledby="library-preview-title" onKeyDown={onKeyDown}
            slotProps={{ transition: { onExited: () => setShown(null) }, paper: { ref: paper, tabIndex: -1 } }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, pl: 3, pr: 1.5, pt: 1.5, pb: 1 }}>
                <Typography id="library-preview-title" component="h2" noWrap title={shown?.path} sx={{ flex: 1, minWidth: 0, fontFamily: fontMono, fontSize: fontSizes.base, fontWeight: 600 }}>
                    {shown?.name}
                </Typography>
                {shown && !blocked && <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0, mr: 0.5 }}>{formatBytes(shown.size)}</Typography>}
                {nav && (
                    <>
                        <Tooltip title={`${t('library.previousImage')} (←)`}>
                            <span><IconButton size="small" aria-label={t('library.previousImage')} disabled={index === 0} onClick={() => go(index - 1)}><ChevronLeft fontSize="small" /></IconButton></span>
                        </Tooltip>
                        <Typography variant="caption" color="text.secondary" aria-live="polite" sx={{ flexShrink: 0, minWidth: 40, textAlign: 'center', fontVariantNumeric: 'tabular-nums' }}>{index + 1} / {siblings.length}</Typography>
                        <Tooltip title={`${t('library.nextImage')} (→)`}>
                            <span><IconButton size="small" aria-label={t('library.nextImage')} disabled={index === siblings.length - 1} onClick={() => go(index + 1)}><ChevronRight fontSize="small" /></IconButton></span>
                        </Tooltip>
                    </>
                )}
                {!blocked && (
                    <Tooltip title={t('library.download')}>
                        <IconButton size="small" aria-label={t('library.download')} onClick={() => shown && onDownload(shown.path)}><Download fontSize="small" /></IconButton>
                    </Tooltip>
                )}
                {shown && actions?.(shown)}
                <Tooltip title={t('common.close')}>
                    <IconButton size="small" aria-label={t('common.close')} onClick={onClose}><Close fontSize="small" /></IconButton>
                </Tooltip>
            </Box>
            <DialogContent sx={{ pt: 0.5, display: 'flex', justifyContent: 'center', alignItems: body.state === 'text' || body.state === 'code' ? 'flex-start' : 'center', minHeight: 160 }}>
                {body.state === 'loading' && <CircularProgress size={28} aria-label={t('tree.loading')} />}
                {body.state === 'error' && <Alert severity="error" sx={{ width: '100%' }}>{body.message || t('library.notPreviewable')}</Alert>}
                {body.state === 'large' && note(t('library.tooLarge'))}
                {body.state === 'unsupported' && note(t('library.notPreviewable'))}
                {body.state === 'blocked' && note(t(shown?.blocked === 'app-data' ? 'projectFiles.blockedAppData' : 'projectFiles.blockedSensitive'), false)}
                {body.state === 'pdf' && shown && (
                    // The browser's PDF viewer, in its own frame: the blob is typed application/pdf and checked to be one.
                    <Box component="iframe" src={body.url} title={shown.name} sx={{ width: '100%', height: '72vh', border: 0, borderRadius: radius.card, bgcolor: 'action.hover' }} />
                )}
                {body.state === 'code' && (
                    <Box sx={{ width: '100%', maxHeight: '72vh', overflow: 'auto', '& > div': { my: 0 } }}>
                        {body.text.length <= HIGHLIGHT_LIMIT
                            ? <CodeBlock code={body.text} language={body.language} />
                            : <Box component="pre" sx={{ m: 0, p: 1.5, whiteSpace: 'pre-wrap', wordBreak: 'break-word', fontFamily: fontMono, fontSize: fontSizes.base, lineHeight: 1.55, bgcolor: 'action.hover', borderRadius: radius.card }}>{body.text}</Box>}
                    </Box>
                )}
                {body.state === 'image' && shown && (
                    <Box component="img" src={body.url} alt={shown.name} onError={() => setBody({ state: 'error', message: '' })}
                        sx={{ display: 'block', maxWidth: '100%', maxHeight: '72vh', objectFit: 'contain', borderRadius: radius.card, bgcolor: 'action.hover' }} />
                )}
                {body.state === 'text' && body.markdown && (
                    <Box sx={{ width: '100%', maxWidth: 880, maxHeight: '72vh', overflow: 'auto', p: 1.5 }}>
                        <Markdown conversation safe text={body.text} />
                    </Box>
                )}
                {body.state === 'text' && !body.markdown && (
                    <Box component="pre" sx={{ m: 0, p: 1.5, width: '100%', maxHeight: '72vh', overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-word', fontFamily: fontMono, fontSize: fontSizes.base, lineHeight: 1.55, bgcolor: 'action.hover', borderRadius: radius.card }}>{body.text}</Box>
                )}
            </DialogContent>
        </Dialog>
    );
}

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type MouseEvent, type ReactNode } from 'react';
import { Box, ButtonBase, Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { apiFetch, type Attachment } from '../client';
import { Attach, ContentCopy, Description, Download, FolderOpen, MoreHoriz, OpenInNew } from './icons';
import { radius } from '@tingly/ui/theme/radius';
import { LibraryPreview, previewKind, saveFile, type PreviewFile } from './project/LibraryPreview';
import { useNotify } from '../hooks/useNotify';

/** A paste longer than this becomes a file instead of filling the box. */
export const PASTE_AS_FILE_CHARS = 4000;
export const PASTE_AS_FILE_LINES = 40;

export const lineCount = (text: string): number => text.split('\n').length;

export const isLongText = (text: string): boolean => text.length > PASTE_AS_FILE_CHARS || lineCount(text) > PASTE_AS_FILE_LINES;

/** The text file a long paste is stored as. */
export const pastedTextFile = (text: string): File => new File([text], 'pasted-text.txt', { type: 'text/plain' });

export const formatSize = (n: number): string => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1 << 10 ? `${Math.round(n / (1 << 10))} KB` : `${n} B`);

/**
 * Whose uploads: a project's (its library), a folder thread's own, or a
 * folder's draft area (the first message of a thread that is not started).
 */
export interface AttachOwner {
    projectId?: string;
    threadId?: string;
    /** The folder project whose next thread the files are for. */
    draftFolderId?: string;
}

const base = (o: AttachOwner) => (o.threadId ? `/api/v1/projects/threads/${o.threadId}` : `/api/v1/projects/${o.projectId ?? o.draftFolderId ?? ''}`);

/** Stores files for a message and returns what to send with it. */
export async function uploadAttachments(owner: AttachOwner, files: File[]): Promise<Attachment[]> {
    const form = new FormData();
    files.forEach((f) => form.append('files', f, f.name));
    const res = await apiFetch(`${base(owner)}/attachments`, { method: 'POST', body: form });
    const body = (await res.json().catch(() => ({}))) as { error?: string; attachments?: Attachment[] };
    if (!res.ok) throw new Error(body.error ?? res.statusText);
    return body.attachments ?? [];
}

/** Hands a file the preview does not know to the browser, as before: it opens or downloads as the browser decides. */
export const openStored = async (url: string) => {
    const res = await apiFetch(url).catch(() => null);
    if (!res?.ok) return;
    window.open(URL.createObjectURL(await res.blob()), '_blank', 'noopener');
};

/** Loads a stored file through the host's fetch (so its auth applies); null once it is gone. */
export function useStoredFile(srcOf: (path: string) => string, path: string, enabled: boolean): string | null | undefined {
    const [url, setUrl] = useState<string | null | undefined>(undefined);
    const source = srcOf(path);
    useEffect(() => {
        if (!enabled) return;
        let made: string | undefined;
        let live = true;
        apiFetch(source)
            .then((r) => (r.ok ? r.blob() : Promise.reject(new Error(r.statusText))))
            .then((b) => { if (live) { made = URL.createObjectURL(b); setUrl(made); } })
            .catch(() => { if (live) setUrl(null); });
        return () => { live = false; if (made) URL.revokeObjectURL(made); };
    }, [source, enabled]);
    return url;
}

function AttachmentChip({ srcOf, item, caption, onOpen }: { srcOf: (path: string) => string; item: Attachment; caption?: string; onOpen: (item: Attachment) => void }) {
    const { t } = useTranslation('projects');
    // The same allowlist the library tree goes by, so everything previewable there previews here too.
    const kind = previewKind(item.name);
    const src = useStoredFile(srcOf, item.path, kind === 'image');
    const gone = src === null;
    // What the file was sent with, while the pointer is on it. The span keeps the tooltip working over a disabled chip.
    const withCaption = (chip: ReactNode) => (caption ? <Tooltip title={caption}><Box component="span" sx={{ display: 'inline-flex' }}>{chip}</Box></Tooltip> : chip);
    if (kind === 'image' && src) {
        return withCaption(
            <ButtonBase onClick={() => onOpen(item)} aria-label={item.name} sx={{ borderRadius: radius.row, overflow: 'hidden', border: 1, borderColor: 'divider' }}>
                <Box component="img" src={src} alt={caption || item.name} sx={{ display: 'block', maxHeight: 120, maxWidth: 200, objectFit: 'cover' }} />
            </ButtonBase>,
        );
    }
    return withCaption(
        <ButtonBase
            onClick={() => (kind ? onOpen(item) : void openStored(srcOf(item.path)))}
            disabled={gone}
            sx={{ display: 'flex', alignItems: 'center', gap: 0.75, px: 1, py: 0.5, borderRadius: radius.row, border: 1, borderColor: 'divider', maxWidth: 240, textAlign: 'left' }}
        >
            <Description fontSize="small" sx={{ color: 'text.secondary', flexShrink: 0 }} />
            <Typography variant="caption" noWrap sx={{ minWidth: 0 }}>{gone ? t('attachments.removed', { name: item.name }) : item.name}</Typography>
            {!gone && <Typography variant="caption" color="text.disabled" sx={{ flexShrink: 0 }}>{formatSize(item.size)}</Typography>}
        </ButtonBase>,
    );
}

/** What a sent file's menu can do beyond opening it, where the surface offers it. */
export interface AttachmentActions {
    /** Puts the file in this conversation's message box again, without uploading it again. */
    attachToDraft?: (item: Attachment) => void;
    /** Shows the file in the project's Library. */
    showInLibrary?: (path: string) => void;
}

/**
 * The ⋯ menu of a sent file (also its right-click menu): open, download under
 * its own name, copy its name, path or caption, attach it to the next message,
 * show it in the Library. Items the surface cannot do are left out.
 */
function AttachmentMenu({ srcOf, item, caption, open, anchor, onClose, actions }: {
    srcOf: (path: string) => string;
    item: Attachment;
    caption?: string;
    open: () => void;
    anchor: { el?: HTMLElement; x?: number; y?: number } | null;
    onClose: () => void;
    actions: AttachmentActions;
}) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const act = (fn: () => void) => () => { onClose(); fn(); };
    const copy = (text: string) => {
        navigator.clipboard?.writeText(text).then(() => notify(t('common.copied'), 'success'), () => notify(t('attachments.copyFailed'), 'error'));
    };
    const item_ = (key: string, icon: ReactNode, label: string, fn: () => void) => (
        <MenuItem key={key} dense onClick={act(fn)}>
            <ListItemIcon>{icon}</ListItemIcon>
            <ListItemText>{label}</ListItemText>
        </MenuItem>
    );
    const atPoint = anchor?.x !== undefined && anchor.y !== undefined;
    return (
        <Menu
            open={!!anchor}
            onClose={onClose}
            anchorEl={atPoint ? undefined : anchor?.el}
            anchorReference={atPoint ? 'anchorPosition' : 'anchorEl'}
            anchorPosition={atPoint ? { top: anchor.y!, left: anchor.x! } : undefined}
            slotProps={{ list: { 'aria-label': t('attachments.actionsFor', { name: item.name }) } }}
        >
            {[
                item_('open', <OpenInNew fontSize="small" />, t('attachments.open'), open),
                item_('download', <Download fontSize="small" />, t('attachments.download'), () => void saveFile(srcOf(item.path), item.name, (m) => notify(m, 'error'))),
                actions.attachToDraft && item_('attach', <Attach fontSize="small" />, t('attachments.attachToDraft'), () => actions.attachToDraft!(item)),
                actions.showInLibrary && item_('library', <FolderOpen fontSize="small" />, t('attachments.showInLibrary'), () => actions.showInLibrary!(item.path)),
                <Divider key="div" />,
                item_('name', <ContentCopy fontSize="small" />, t('attachments.copyName'), () => copy(item.name)),
                item_('path', <ContentCopy fontSize="small" />, t('attachments.copyPath'), () => copy(item.path)),
                caption && item_('caption', <ContentCopy fontSize="small" />, t('attachments.copyCaption'), () => copy(caption)),
            ]}
        </Menu>
    );
}

/** A sent file with its ⋯ menu: the button shows on hover or focus (always on a touch screen), right-click opens the same menu. */
function AttachmentItem({ srcOf, item, caption, onOpen, actions }: { srcOf: (path: string) => string; item: Attachment; caption?: string; onOpen: (item: Attachment) => void; actions: AttachmentActions }) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<{ el?: HTMLElement; x?: number; y?: number } | null>(null);
    const open = () => (previewKind(item.name) ? onOpen(item) : void openStored(srcOf(item.path)));
    const onContextMenu = (e: MouseEvent) => {
        e.preventDefault();
        setAnchor({ x: e.clientX, y: e.clientY });
    };
    return (
        <Box
            component="span"
            data-attachment-path={item.path}
            onContextMenu={onContextMenu}
            sx={{
                position: 'relative', display: 'inline-flex', borderRadius: radius.row,
                '& .attachment-more': { opacity: 0, transition: 'opacity .15s' },
                '&:hover .attachment-more, &:focus-within .attachment-more, & .attachment-more[aria-expanded="true"]': { opacity: 1 },
                '@media (hover: none)': { '& .attachment-more': { opacity: 1 } },
            }}
        >
            <AttachmentChip srcOf={srcOf} item={item} caption={caption} onOpen={onOpen} />
            <IconButton
                className="attachment-more"
                size="small"
                aria-label={t('attachments.actionsFor', { name: item.name })}
                aria-haspopup="menu"
                aria-expanded={anchor ? 'true' : undefined}
                onClick={(e) => setAnchor({ el: e.currentTarget })}
                sx={{ position: 'absolute', top: -8, right: -8, p: 0.25, bgcolor: 'background.paper', border: 1, borderColor: 'divider', boxShadow: 1, '&:hover': { bgcolor: 'background.paper' } }}
            >
                <MoreHoriz sx={{ fontSize: 16 }} />
            </IconButton>
            <AttachmentMenu srcOf={srcOf} item={item} caption={caption} open={open} anchor={anchor} onClose={() => setAnchor(null)} actions={actions} />
        </Box>
    );
}

/** Where an owner's stored files are read from. */
const useSrcOf = ({ threadId, projectId, draftFolderId }: AttachOwner) => useCallback((path: string) => (threadId
    ? `/api/v1/projects/threads/${threadId}/attachments/file?path=${encodeURIComponent(path)}`
    : `/api/v1/projects/${projectId ?? draftFolderId ?? ''}/library/file?path=${encodeURIComponent(path)}`),
    [threadId, projectId, draftFolderId]);

/** The previewed file, and the images its next and previous step to; closed when `file` is null. */
function PreviewDialog({ srcOf, files, file, onOpen, onClose }: { srcOf: (path: string) => string; files: Attachment[]; file: PreviewFile | null; onOpen: (file: PreviewFile) => void; onClose: () => void }) {
    const notify = useNotify();
    // The images among the files, in order: the preview steps through them like through a library folder.
    const images = useMemo(() => files.filter((a) => previewKind(a.name) === 'image').map(({ path, name, size }) => ({ path, name, size })), [files]);
    const download = (path: string) => {
        const name = files.find((a) => a.path === path)?.name ?? path.split('/').pop() ?? path;
        void saveFile(srcOf(path), name, (m) => notify(m, 'error'));
    };
    return <LibraryPreview srcOf={srcOf} file={file} siblings={images} onNavigate={onOpen} onClose={onClose} onDownload={download} />;
}

const GalleryContext = createContext<((file: PreviewFile) => void) | null>(null);
const NO_ACTIONS: AttachmentActions = {};
const ActionsContext = createContext<AttachmentActions>(NO_ACTIONS);

/**
 * One preview for a whole conversation: every chip below opens it, and its
 * images are all the images of `files` (the conversation's, however many
 * messages they came in), so Left/Right step from one message's image to the
 * next one's. Without it a chip previews alone, among its own message's files.
 */
export function AttachmentGallery({ owner, files, actions, children }: { owner: AttachOwner; files: Attachment[]; actions?: AttachmentActions; children: ReactNode }) {
    const [preview, setPreview] = useState<PreviewFile | null>(null);
    const srcOf = useSrcOf(owner);
    const close = useCallback(() => setPreview(null), []);
    const attachToDraft = actions?.attachToDraft;
    const showInLibrary = actions?.showInLibrary;
    const value = useMemo(() => ({ attachToDraft, showInLibrary }), [attachToDraft, showInLibrary]);
    return (
        <GalleryContext.Provider value={setPreview}>
            <ActionsContext.Provider value={value}>
                {children}
            </ActionsContext.Provider>
            <PreviewDialog srcOf={srcOf} files={files} file={preview} onOpen={setPreview} onClose={close} />
        </GalleryContext.Provider>
    );
}

/**
 * The files a sent message carries: thumbnails for images, a preview chip for
 * the kinds the library previews (Markdown included), a plain open for the
 * rest; each has a ⋯ menu for its other actions.
 */
export function AttachmentChips({ owner, items, align = 'flex-end', captions }: { owner: AttachOwner; items: Attachment[]; align?: 'flex-start' | 'flex-end'; captions?: Record<string, string> }) {
    const gallery = useContext(GalleryContext);
    const actions = useContext(ActionsContext);
    const [preview, setPreview] = useState<PreviewFile | null>(null);
    // Stable across renders, so a re-render of the chips does not refetch the open preview.
    const srcOf = useSrcOf(owner);
    if (items.length === 0) return null;
    return (
        <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, justifyContent: align, mb: 0.75, pt: 0.5 }}>
            {/* data-attachment-path (on each item): a files list's "show in conversation" finds the message by it. */}
            {items.map((a) => <AttachmentItem key={a.path} srcOf={srcOf} item={a} caption={captions?.[a.path]} onOpen={gallery ?? setPreview} actions={actions} />)}
            {!gallery && <PreviewDialog srcOf={srcOf} files={items} file={preview} onOpen={setPreview} onClose={() => setPreview(null)} />}
        </Box>
    );
}

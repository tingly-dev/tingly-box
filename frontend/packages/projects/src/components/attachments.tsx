import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { Box, ButtonBase, Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { apiFetch, type Attachment } from '../client';
import { Attach, ContentCopy, Description, Download, FileMissing, FolderOpen, MoreHoriz, OpenInNew, Star, StarBorder } from './icons';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { LibraryPreview, previewKind, type PreviewFile } from './project/LibraryPreview';
import { saveFile } from '../utils/download';
import { useNotify } from '../hooks/useNotify';
import { useBookmarkToggle } from './MessageBookmarks';

type BookmarkToggle = NonNullable<ReturnType<typeof useBookmarkToggle>>;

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

/** A tile's size: every sent file, image or not, is one of these, so a message's files line up as one row of equal tiles. */
const TILE_W = 120;
const TILE_FACE = 88;

/** What the tile shows for a file with no thumbnail: its extension, e.g. "PDF". */
const extLabel = (name: string): string => {
    const dot = name.lastIndexOf('.');
    return dot > 0 && dot < name.length - 1 ? name.slice(dot + 1).toUpperCase().slice(0, 5) : '';
};

function AttachmentChip({ srcOf, item, caption, onOpen }: { srcOf: (path: string) => string; item: Attachment; caption?: string; onOpen: (item: Attachment) => void }) {
    const { t } = useTranslation('projects');
    // The same allowlist the library tree goes by, so everything previewable there previews here too.
    const kind = previewKind(item.name);
    const src = useStoredFile(srcOf, item.path, kind === 'image');
    const gone = src === null;
    const ext = extLabel(item.name);
    // What the file was sent with, while the pointer is on it. The span keeps the tooltip working over a disabled chip.
    const withCaption = (chip: ReactNode) => (caption ? <Tooltip title={caption}><Box component="span" sx={{ display: 'inline-flex' }}>{chip}</Box></Tooltip> : chip);
    // One tile for every kind: the face is the image's thumbnail, or the extension; the name and size sit under it.
    const face = gone
        ? <FileMissing sx={{ color: 'text.disabled' }} />
        : kind === 'image' && src
            ? <Box component="img" src={src} alt={caption || item.name} sx={{ display: 'block', width: '100%', height: '100%', objectFit: 'cover' }} />
            : ext
                ? <Typography component="span" sx={{ fontFamily: fontMono, fontSize: fontSizes.base, fontWeight: 600, letterSpacing: '0.04em', color: 'text.secondary' }}>{ext}</Typography>
                : <Description sx={{ color: 'text.secondary' }} />;
    return withCaption(
        <ButtonBase
            // Every kind opens the preview: one it cannot show says so there, beside Download.
            onClick={() => onOpen(item)}
            disabled={gone}
            aria-label={gone ? t('attachments.removed', { name: item.name }) : item.name}
            sx={{ display: 'flex', flexDirection: 'column', alignItems: 'stretch', width: TILE_W, borderRadius: radius.row, border: 1, borderColor: 'divider', overflow: 'hidden', textAlign: 'left', bgcolor: 'background.paper', '&:hover': { borderColor: 'text.disabled' } }}
        >
            <Box sx={{ height: TILE_FACE, display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'action.hover', borderBottom: 1, borderColor: 'divider' }}>{face}</Box>
            <Box sx={{ px: 0.75, py: 0.5, minWidth: 0 }}>
                <Typography variant="caption" noWrap component="div" title={item.name} sx={{ color: gone ? 'text.disabled' : 'text.primary', textDecoration: gone ? 'line-through' : undefined }}>{item.name}</Typography>
                <Typography variant="caption" noWrap component="div" color="text.disabled">{gone ? t('attachments.removedShort') : formatSize(item.size)}</Typography>
            </Box>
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
function AttachmentMenu({ srcOf, item, caption, open, anchor, onClose, actions, bookmark }: {
    srcOf: (path: string) => string;
    item: Attachment;
    caption?: string;
    /** Left out in the preview, where the file is already open and Download is beside the menu. */
    open?: () => void;
    anchor: { el?: HTMLElement; x?: number; y?: number } | null;
    onClose: () => void;
    actions: AttachmentActions;
    /** A sent file's bookmark (its event's), where the conversation can save one. */
    bookmark?: BookmarkToggle;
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
                bookmark && item_('bookmark', bookmark.saved ? <Star fontSize="small" /> : <StarBorder fontSize="small" />, bookmark.label, () => void bookmark.toggle()),
                bookmark && <Divider key="bookmark-div" />,
                open && item_('open', <OpenInNew fontSize="small" />, t('attachments.open'), open),
                open && item_('download', <Download fontSize="small" />, t('attachments.download'), () => void saveFile(srcOf(item.path), item.name, (m) => notify(m, 'error'))),
                actions.attachToDraft && item_('attach', <Attach fontSize="small" />, t('attachments.attachToDraft'), () => actions.attachToDraft!(item)),
                actions.showInLibrary && item_('library', <FolderOpen fontSize="small" />, t('attachments.showInLibrary'), () => actions.showInLibrary!(item.path)),
                open || actions.attachToDraft || actions.showInLibrary ? <Divider key="div" /> : null,
                item_('name', <ContentCopy fontSize="small" />, t('attachments.copyName'), () => copy(item.name)),
                item_('path', <ContentCopy fontSize="small" />, t('attachments.copyPath'), () => copy(item.path)),
                caption && item_('caption', <ContentCopy fontSize="small" />, t('attachments.copyCaption'), () => copy(caption)),
            ]}
        </Menu>
    );
}

/** The ⋯ menu in a sent file's preview: the same actions, less Open and Download, which the preview already is and has. The Library and the project files tab put it in their previews too, with no actions: copy name and path. */
export function PreviewMenu({ srcOf, item, caption, actions, onClosePreview }: { srcOf: (path: string) => string; item: Attachment; caption?: string; actions: AttachmentActions; onClosePreview: () => void }) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<{ el?: HTMLElement } | null>(null);
    // Attaching closes the preview, so the box with the file in it is in view.
    const inPreview = useMemo<AttachmentActions>(() => ({
        attachToDraft: actions.attachToDraft && ((a) => { onClosePreview(); actions.attachToDraft!(a); }),
        showInLibrary: actions.showInLibrary && ((p) => { onClosePreview(); actions.showInLibrary!(p); }),
    }), [actions, onClosePreview]);
    return (
        <>
            <Tooltip title={t('common.more')}>
                <IconButton size="small" aria-label={t('attachments.actionsFor', { name: item.name })} aria-haspopup="menu" onClick={(e) => setAnchor({ el: e.currentTarget })}>
                    <MoreHoriz fontSize="small" />
                </IconButton>
            </Tooltip>
            <AttachmentMenu srcOf={srcOf} item={item} caption={caption} anchor={anchor} onClose={() => setAnchor(null)} actions={inPreview} />
        </>
    );
}

/** A sent file with its ⋯ menu: the button shows on hover or focus (always on a touch screen), right-click opens the same menu. */
function AttachmentItem({ srcOf, item, caption, onOpen, actions, event }: { srcOf: (path: string) => string; item: Attachment; caption?: string; onOpen: (item: Attachment) => void; actions: AttachmentActions; /** The event that carries a sent file: its bookmark is the file's. */ event?: string }) {
    const { t } = useTranslation('projects');
    const bookmark = useBookmarkToggle({ target: event, file: true }) ?? undefined;
    const [anchor, setAnchor] = useState<{ el?: HTMLElement; x?: number; y?: number } | null>(null);
    const open = () => onOpen(item);
    const onContextMenu = (e: MouseEvent) => {
        e.preventDefault();
        setAnchor({ x: e.clientX, y: e.clientY });
    };
    return (
        <Box
            component="span"
            data-attachment-path={item.path}
            // A bookmark's jump finds a sent file by its event, also inside a row of files.
            data-message-id={event}
            onContextMenu={onContextMenu}
            sx={{
                position: 'relative', display: 'inline-flex', borderRadius: radius.row,
                '& .attachment-more': { opacity: 0, transition: 'opacity .15s' },
                '&:hover .attachment-more, &:focus-within .attachment-more, & .attachment-more[aria-expanded="true"]': { opacity: 1 },
                '@media (hover: none)': { '& .attachment-more': { opacity: 1 } },
            }}
        >
            <AttachmentChip srcOf={srcOf} item={item} caption={caption} onOpen={onOpen} />
            {bookmark?.saved && (
                <Tooltip title={t('bookmarks.fileSaved')}>
                    <Box component="span" role="img" aria-label={t('bookmarks.fileSaved')}
                        sx={{ position: 'absolute', top: 4, left: 4, width: 22, height: 22, borderRadius: '50%', display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'background.paper', border: 1, borderColor: 'divider', color: 'text.secondary' }}>
                        <Star sx={{ fontSize: 14 }} />
                    </Box>
                </Tooltip>
            )}
            <IconButton
                className="attachment-more"
                size="small"
                aria-label={t('attachments.actionsFor', { name: item.name })}
                aria-haspopup="menu"
                aria-expanded={anchor ? 'true' : undefined}
                onClick={(e) => setAnchor({ el: e.currentTarget })}
                sx={{ position: 'absolute', top: 4, right: 4, p: 0.25, bgcolor: 'background.paper', border: 1, borderColor: 'divider', boxShadow: 1, '&:hover': { bgcolor: 'background.paper' } }}
            >
                <MoreHoriz sx={{ fontSize: 16 }} />
            </IconButton>
            <AttachmentMenu srcOf={srcOf} item={item} caption={caption} open={open} anchor={anchor} onClose={() => setAnchor(null)} actions={actions} bookmark={bookmark} />
        </Box>
    );
}

/** Where an owner's stored files are read from. */
const useSrcOf = ({ threadId, projectId, draftFolderId }: AttachOwner) => useCallback((path: string) => (threadId
    ? `/api/v1/projects/threads/${threadId}/attachments/file?path=${encodeURIComponent(path)}`
    : `/api/v1/projects/${projectId ?? draftFolderId ?? ''}/library/file?path=${encodeURIComponent(path)}`),
    [threadId, projectId, draftFolderId]);

/** The previewed file, and the images its next and previous step to; closed when `file` is null. */
function PreviewDialog({ srcOf, files, file, onOpen, onClose, actions, captions }: { srcOf: (path: string) => string; files: Attachment[]; file: PreviewFile | null; onOpen: (file: PreviewFile) => void; onClose: () => void; actions: AttachmentActions; captions?: Record<string, string> }) {
    const notify = useNotify();
    // The images among the files, in order: the preview steps through them like through a library folder.
    const images = useMemo(() => files.filter((a) => previewKind(a.name) === 'image').map(({ path, name, size }) => ({ path, name, size })), [files]);
    const download = (path: string) => {
        const name = files.find((a) => a.path === path)?.name ?? path.split('/').pop() ?? path;
        void saveFile(srcOf(path), name, (m) => notify(m, 'error'));
    };
    const menu = (shown: PreviewFile) => {
        const item = files.find((a) => a.path === shown.path);
        return item && <PreviewMenu srcOf={srcOf} item={item} caption={captions?.[item.path]} actions={actions} onClosePreview={onClose} />;
    };
    return <LibraryPreview srcOf={srcOf} file={file} siblings={images} onNavigate={onOpen} onClose={onClose} onDownload={download} actions={menu} />;
}

const GalleryContext = createContext<((file: PreviewFile) => void) | null>(null);
const NO_ACTIONS: AttachmentActions = {};
const ActionsContext = createContext<AttachmentActions>(NO_ACTIONS);
/** What each file of the conversation was sent with, filled in by its chips, so the shared preview can copy it too. */
const CaptionsContext = createContext<Map<string, string> | null>(null);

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
    const captions = useRef(new Map<string, string>()).current;
    return (
        <GalleryContext.Provider value={setPreview}>
            <ActionsContext.Provider value={value}>
                <CaptionsContext.Provider value={captions}>
                    {children}
                </CaptionsContext.Provider>
            </ActionsContext.Provider>
            <PreviewDialog srcOf={srcOf} files={files} file={preview} onOpen={setPreview} onClose={close} actions={value} captions={Object.fromEntries(captions)} />
        </GalleryContext.Provider>
    );
}

/**
 * The files a sent message carries: thumbnails for images, a preview chip for
 * the kinds the library previews (Markdown included), a plain open for the
 * rest; each has a ⋯ menu for its other actions.
 */
export function AttachmentChips({ owner, items, align = 'flex-end', captions, events, src }: { owner: AttachOwner; items: Attachment[]; align?: 'flex-start' | 'flex-end'; captions?: Record<string, string>; /** Sent files' events by path: each such chip can be bookmarked. */ events?: Record<string, string>; /** Where the files are read from, when not the owner's uploads. */ src?: (path: string) => string }) {
    const gallery = useContext(GalleryContext);
    const actions = useContext(ActionsContext);
    const shared = useContext(CaptionsContext);
    useEffect(() => {
        if (!shared || !captions) return;
        for (const [path, caption] of Object.entries(captions)) if (caption) shared.set(path, caption);
    }, [shared, captions]);
    const [preview, setPreview] = useState<PreviewFile | null>(null);
    // Stable across renders, so a re-render of the chips does not refetch the open preview.
    const ownerSrc = useSrcOf(owner);
    const srcOf = src ?? ownerSrc;
    if (items.length === 0) return null;
    return (
        <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, justifyContent: align, mb: 0.75 }}>
            {/* data-attachment-path (on each item): a files list's "show in conversation" finds the message by it. */}
            {items.map((a) => <AttachmentItem key={a.path} srcOf={srcOf} item={a} caption={captions?.[a.path]} onOpen={gallery ?? setPreview} actions={actions} event={events?.[a.path]} />)}
            {!gallery && <PreviewDialog srcOf={srcOf} files={items} file={preview} onOpen={setPreview} onClose={() => setPreview(null)} actions={actions} captions={captions} />}
        </Box>
    );
}

/**
 * The images a tool result showed the agent (Claude Code's Read on an image
 * file, a screenshot tool), as the same tiles and preview as sent files. Each
 * item's path is the stored image's name, read through the project's
 * tool-images route. They are not uploads, so they preview on their own,
 * apart from the conversation's gallery, with no message actions.
 */
export function ToolImageChips({ projectId, items, align = 'flex-start' }: { projectId: string; items: Attachment[]; align?: 'flex-start' | 'flex-end' }) {
    const src = useCallback((name: string) => `/api/v1/projects/${projectId}/tool-images/${encodeURIComponent(name)}`, [projectId]);
    return (
        <GalleryContext.Provider value={null}>
            <ActionsContext.Provider value={NO_ACTIONS}>
                <CaptionsContext.Provider value={null}>
                    <AttachmentChips owner={{ projectId }} src={src} items={items} align={align} />
                </CaptionsContext.Provider>
            </ActionsContext.Provider>
        </GalleryContext.Provider>
    );
}

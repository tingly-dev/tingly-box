import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react';
import { Box, IconButton, Paper, Tooltip, Typography } from '@mui/material';
import { useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Close, Star, StarBorder } from './icons';
import { useNotify } from '../hooks/useNotify';
import { saveBookmark, useBookmarks, type SavedMessage } from '../hooks/useBookmarks';

const Scope = createContext<{ project: string; thread: string; saved: Set<string> } | null>(null);

/** A bookmark's state and toggle, for a star button or a menu item; null where nothing can be saved. */
export function useBookmarkToggle({ target, aliases, thread, project, file }: {
    target?: string; aliases?: string[]; thread?: string; project?: string; /** Names it "Bookmark file". */ file?: boolean;
}) {
    const scope = useContext(Scope);
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [pending, setPending] = useState(false);
    const pid = project ?? scope?.project;
    const tid = thread ?? scope?.thread;
    if (!pid || !tid || !target) return null;
    // A report may have been saved before its preceding reply was loaded.
    const savedId = !scope || scope.saved.has(target) ? target : aliases?.find(id => scope.saved.has(id));
    const saved = !!savedId;
    const toggle = async () => {
        setPending(true);
        try { await saveBookmark(pid, tid, savedId ?? target, saved); }
        catch (e) { notify((e as Error).message, 'error'); }
        finally { setPending(false); }
    };
    return { saved, pending, toggle, label: t(saved ? 'bookmarks.remove' : file ? 'bookmarks.addFile' : 'bookmarks.add') };
}

export function BookmarkButton(props: {
    target?: string; aliases?: string[]; thread?: string; project?: string; file?: boolean;
}) {
    const state = useBookmarkToggle(props);
    if (!state) return null;
    const { saved, pending, toggle, label } = state;
    return <Tooltip title={label}>
        <IconButton size="small" disabled={pending} aria-label={label} aria-pressed={saved}
            sx={{ color: 'text.secondary', '@media (pointer: coarse)': { width: 44, height: 44 } }}
            onClick={toggle}>
            {saved ? <Star sx={{ fontSize: 16 }} /> : <StarBorder sx={{ fontSize: 16 }} />}
        </IconButton>
    </Tooltip>;
}

/** Whether a bookmark scope is around (a conversation or a files list that read its bookmarks). */
export const useBookmarkScope = () => useContext(Scope);

/**
 * The saved state for stars outside a conversation (the Files page): the
 * scope's bookmarks, read once. Each star names its own thread.
 */
export function BookmarkScope({ project, children }: { project: string; children: ReactNode }) {
    const { rows } = useBookmarks(project);
    const scope = useMemo(() => rows ? { project, thread: '', saved: savedIds(rows) } : null, [project, rows]);
    return <Scope.Provider value={scope}>{children}</Scope.Provider>;
}

// A coordinator's copy of a thread's file is saved as the original: the copy shows saved too.
const savedIds = (rows: SavedMessage[]) => new Set(rows.flatMap(r => r.copy_id ? [r.id, r.copy_id] : [r.id]));

interface Props {
    project: string;
    thread: string;
    target?: string;
    ready: boolean;
    locate?: (id: string) => Promise<void>;
    scroller: RefObject<HTMLElement | null>;
    prepare: () => void;
    children: ReactNode;
}

// Each pane owns its scope. Only the addressed pane resolves a jump; don't
// search another pane's DOM or treat a bookmark URL as permission to read it.
export function MessageBookmarks({ project, thread, children, ...jump }: Props) {
    const { rows, error } = useBookmarks(project, thread);
    const scope = useMemo(() => rows ? { project, thread, saved: savedIds(rows) } : null, [project, thread, rows]);
    return <Scope.Provider value={scope}>
        {children}
        {jump.target && jump.ready && (rows || error) && (
            <BookmarkVisit {...jump} row={rows?.find(r => r.id === jump.target && !r.copy_id)} />
        )}
    </Scope.Provider>;
}

type VisitProps = Pick<Props, 'locate' | 'scroller' | 'prepare'> & { row?: SavedMessage };

// Even a second click on the same URL is a new visit. Reset only the
// reveal/card, not the transcript, composer draft or active side question.
function BookmarkVisit(props: VisitProps) {
    const { key } = useLocation();
    return <BookmarkReveal key={`${key}:${props.row?.id}`} {...props} />;
}

function BookmarkReveal({ row, locate, scroller, prepare }: VisitProps) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const target = row?.id;
    const [closed, setClosed] = useState(false);
    const start = useRef(prepare);
    useEffect(() => { start.current = prepare; }, [prepare]);
    const side = row?.side;
    useEffect(() => {
        const missing = () => notify(t('bookmarks.unavailable'), 'info');
        if (!target) { missing(); return; }
        if (side) return;
        start.current();
        let stopped = false;
        let frame = 0;
        let attempts = 0;
        const reveal = () => {
            if (stopped) return;
            const el = scroller.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(target)}"], [data-report-ids~="${CSS.escape(target)}"]`);
            if (!el) {
                if (++attempts > 60) missing();
                else frame = requestAnimationFrame(reveal);
                return;
            }
            el.querySelector<HTMLElement>('[data-clamp][aria-expanded="false"]')?.click();
            el.tabIndex = -1;
            el.focus({ preventScroll: true });
            el.scrollIntoView({ block: 'center' });
            el.animate?.([{ outline: '2px solid currentColor' }, { outline: '2px solid transparent' }], { duration: 2000 });
        };
        void (locate?.(target) ?? Promise.resolve()).then(() => {
            if (!stopped) frame = requestAnimationFrame(reveal);
        }, () => { if (!stopped) missing(); });
        return () => { stopped = true; cancelAnimationFrame(frame); };
    }, [target, side, locate, scroller, notify, t]);
    const focusCard = useMemo(() => (el: HTMLDivElement | null) => el?.focus({ preventScroll: true }), []);
    if (!row?.side || !row.text || closed) return null;
    return (
        <Paper elevation={3} tabIndex={-1} ref={focusCard}
            sx={{ position: 'absolute', bottom: 12, left: 12, right: 12, mx: 'auto', maxWidth: 680, maxHeight: '60%', overflow: 'auto', p: 2, zIndex: 3, border: 1, borderColor: 'divider' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{t('bookmarks.saved')} · {t(row.side === 'question' ? 'bookmarks.user' : 'bookmarks.assistant')}</Typography>
                <BookmarkButton target={row.id} />
                <IconButton size="small" onClick={() => setClosed(true)} aria-label={t('common.close')}><Close fontSize="small" /></IconButton>
            </Box>
            <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{row.text}</Typography>
        </Paper>
    );
}

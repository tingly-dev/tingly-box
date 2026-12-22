import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react';
import { Box, IconButton, Paper, Tooltip, Typography } from '@mui/material';
import { useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Close, Star, StarBorder } from './icons';
import { useNotify } from '../hooks/useNotify';
import { saveBookmark, useBookmarks, type SavedMessage, type SideMessage } from '../hooks/useBookmarks';

const Scope = createContext<{ project: string; thread: string; saved: Set<string> } | null>(null);

export function BookmarkButton({ target, aliases, side, thread, project }: {
    target?: string; aliases?: string[]; side?: SideMessage; thread?: string; project?: string;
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
    const label = t(saved ? 'bookmarks.remove' : side ? 'bookmarks.share' : 'bookmarks.add');
    return <Tooltip title={label}>
        <IconButton size="small" disabled={pending} aria-label={label} aria-pressed={saved}
            sx={{ color: 'text.secondary', '@media (pointer: coarse)': { width: 44, height: 44 } }}
            onClick={async () => {
                setPending(true);
                try { await saveBookmark(pid, tid, savedId ?? target, saved, side); }
                catch (e) { notify((e as Error).message, 'error'); }
                finally { setPending(false); }
            }}>
            {saved ? <Star sx={{ fontSize: 16 }} /> : <StarBorder sx={{ fontSize: 16 }} />}
        </IconButton>
    </Tooltip>;
}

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
    const scope = useMemo(() => rows ? { project, thread, saved: new Set(rows.map(r => r.id)) } : null, [project, thread, rows]);
    return <Scope.Provider value={scope}>
        {children}
        {jump.target && jump.ready && (rows || error) && (
            <BookmarkVisit {...jump} row={rows?.find(r => r.id === jump.target)} />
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

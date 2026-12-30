import { useState, type MouseEvent, type ReactElement, type ReactNode } from 'react';
import { Box, ClickAwayListener, IconButton, Link, Stack, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread, ThreadLink } from '../../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { timeAgo } from '../../../utils/format';
import { DiffIcon } from '../../icons';
import { ListRow } from '../../ListRow';
import { colorOf, keyParts, LinkIcon, linkKey, linkParts, linkTrouble, rowParts, stop, subRowSx, useLinkRef, type Part } from './linkView';
import { peekRowSx, useLinkPeek } from './useLinkPeek';
import { canShowFiles, PrDiffDialog } from './PrDiffDialog';
import { canResolveConflicts, useResolveConflicts } from './ConflictBadge';
import { pill } from '../pillStyle';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { elevation } from '@tingly/ui/theme/elevation';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { linkRow, panelWidth } from '../../../theme/tokens';

export { pill };

/**
 * One issue or PR, the same component on every surface that lists one
 * (`.design/projects-thread-rail.md`, "One link component"). What differs
 * between surfaces is configuration in `LINK_SURFACES`, not a copy of the row:
 * adding an action or a surface is one entry here.
 */

/** What a row can offer at its end. Files changed shows only for an open PR whose changes can be read, and needs the thread. */
export type LinkAction = 'files' | 'refresh' | 'details';

export interface LinkSurface {
    /**
     * The shape: `line` one line (the composer strip, the pill cards), `stacked`
     * title over a status line (the rail), `list` the thread list's `ListRow`
     * (the Issues & PRs list), `sub` an indented sub-line under a thread's row.
     */
    layout: 'line' | 'stacked' | 'list' | 'sub';
    /** A "PR" / "Issue" column before the title. */
    kindName: boolean;
    /** Which status words: `key` without a plain "Open", `all` every one, `row` problems last and no "Open". */
    status: 'key' | 'all' | 'row';
    /** How old the GitHub reading is: not shown, on the status line, or short at the row's end. A failed refresh shows as "could not refresh" wherever the age would. */
    age: 'none' | 'inline' | 'meta';
    /** The buttons at the row's end, in this order. Files changed is always visible; refresh and details per `reveal`. */
    actions: readonly LinkAction[];
    /** `hover`: refresh and details show when the row is hovered or focused (always where there is no hover), never out of the tab order. */
    reveal: 'hover' | 'always';
    /** The details float up: the row sits at the bottom of the screen. */
    above: boolean;
}

const ALL: readonly LinkAction[] = ['files', 'refresh', 'details'];

export const LINK_SURFACES = {
    /** The list the composer strip (and its list chip) opens above the message box. */
    strip: { layout: 'line', kindName: true, status: 'key', age: 'none', actions: ALL, reveal: 'hover', above: true },
    /** The card a pill shows on hover: a single PR/issue pill's, the `+N` pill's. */
    card: { layout: 'line', kindName: true, status: 'key', age: 'none', actions: ALL, reveal: 'hover', above: false },
    /** The thread rail's Pull requests and Issues cards. */
    rail: { layout: 'stacked', kindName: false, status: 'all', age: 'inline', actions: ALL, reveal: 'hover', above: false },
    /** The project's Issues & PRs list (Threads tab). */
    projectList: { layout: 'list', kindName: false, status: 'row', age: 'meta', actions: ALL, reveal: 'hover', above: false },
    /** Under a thread's row in the thread list: the whole picture at a glance, no buttons. */
    threadList: { layout: 'sub', kindName: false, status: 'all', age: 'none', actions: [], reveal: 'always', above: false },
} as const satisfies Record<string, LinkSurface>;

export type LinkSurfaceName = keyof typeof LINK_SURFACES;

const clip = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 } as const;
const href = (l: ThreadLink) => (l.url.startsWith('https://') ? l.url : undefined);

/** The button that opens a PR's changes, beside its refresh and details buttons. */
export function FilesButton({ link, onClick }: { link: ThreadLink; onClick: () => void }) {
    const { t } = useTranslation('projects');
    return (
        <Tooltip title={t('links.files')}>
            <IconButton size="small" aria-label={t('links.filesOf', { ref: `${link.repo}#${link.number}` })} onClick={onClick}
                sx={{ p: iconButtonPadding.inline, color: 'text.secondary', '@media (pointer: coarse)': { minWidth: 36, minHeight: 36 } }}>
                <DiffIcon sx={{ fontSize: iconSize.sm }} />
            </IconButton>
        </Tooltip>
    );
}

/**
 * One issue or PR on the surface `surface` names. `thread` is the thread that
 * recorded it (Files changed and the diff need it); `threadId` alone is enough
 * for refresh. `trail` goes under a `list` row (the threads it belongs to).
 */
export function LinkItem({ link, surface, thread, threadId, trail, siblings }: { link: ThreadLink; surface: LinkSurfaceName; thread?: Thread; threadId?: string; trail?: ReactNode; /** The thread's links, when `thread` is not given: they say whether the item needs its repository named. */ siblings?: ThreadLink[] }) {
    const cfg: LinkSurface = LINK_SURFACES[surface];
    const { t, i18n } = useTranslation('projects');
    const [files, setFiles] = useState(false);
    const ref = useLinkRef(siblings ?? thread?.links)(link);
    const id = thread?.id ?? threadId;
    const live = cfg.actions.length > 0;
    const showFiles = cfg.actions.includes('files') && !!thread && canShowFiles(link);
    // The details card carries the same actions as the row (Files changed, refresh), not a subset.
    const resolve = useResolveConflicts(thread, link);
    const peek = useLinkPeek(link, cfg.actions.includes('refresh') ? id : undefined, cfg.above, {
        onFiles: showFiles ? () => setFiles(true) : undefined,
        onResolve: live && canResolveConflicts(thread, link) ? resolve.start : undefined,
    });
    const actions = live && (
        <Box sx={{ display: 'flex', alignItems: 'center', flexShrink: 0, ...(cfg.layout === 'stacked' ? { mt: -0.25 } : {}) }}>
            {showFiles && <FilesButton link={link} onClick={() => setFiles(true)} />}
            {cfg.actions.some((a) => a !== 'files') && peek.actions}
        </Box>
    );
    const rowProps = live ? peek.row : {};
    const revealSx = live && cfg.reveal === 'hover' ? peekRowSx : {};
    const overlay = live && (
        <>
            {peek.overlay}
            {files && thread && <PrDiffDialog thread={thread} link={link} open onClose={() => setFiles(false)} />}
            {resolve.confirm}
        </>
    );

    const parts: Part[] = cfg.status === 'key' ? keyParts(link, t) : cfg.status === 'row' ? rowParts(link, t) : linkParts(link, t);
    const partSpans = (shrink: boolean) => parts.map((p) => <Box key={p.text} component="span" sx={{ ...(shrink ? { flexShrink: 0 } : {}), color: (th) => colorOf(th, p.tone) }}>{p.text}</Box>);
    const age = cfg.age === 'none' ? '' : timeAgo(link.refreshed_at, i18n.language);
    const stale = cfg.age !== 'none' && link.last_error
        ? <Box component="span" title={link.last_error} sx={{ flexShrink: 0, color: (th) => colorOf(th, 'warning') }}>{t('links.stale', { age })}</Box>
        : null;
    const title = (sx: object, color = 'text.primary') => (
        <Link href={href(link)} target="_blank" rel="noopener noreferrer" underline="hover" color={color} title={`${link.repo}#${link.number} ${link.title}`} sx={sx}>
            {ref} {link.title}
        </Link>
    );

    if (cfg.layout === 'sub') {
        return (
            <Box data-link-row={`${link.kind}-${link.number}`} sx={subRowSx}>
                <LinkIcon link={link} />
                {title({ ...clip, flex: '1 1 7rem' })}
                {partSpans(true)}
            </Box>
        );
    }
    if (cfg.layout === 'stacked') {
        return (
            <Stack {...rowProps} direction="row" spacing={0.75} sx={{ alignItems: 'flex-start', minWidth: 0, py: 0.75, borderTop: 1, borderColor: 'divider', ...revealSx }}>
                <LinkIcon link={link} />
                <Box sx={{ minWidth: 0, flex: 1 }}>
                    {title({ ...clip, display: 'block', fontSize: fontSizes.sm, lineHeight: 1.4 })}
                    <Box sx={{ display: 'flex', flexWrap: 'wrap', columnGap: 0.75, fontSize: fontSizes.sm, color: 'text.secondary', lineHeight: 1.4 }}>
                        {partSpans(false)}
                        {stale ?? (link.state === 'open' && age && <Box component="span" title={t('links.readTitle')}>{age}</Box>)}
                    </Box>
                </Box>
                {actions}
                {overlay}
            </Stack>
        );
    }
    if (cfg.layout === 'list') {
        return (
            <Box {...rowProps} sx={revealSx}>
                <ListRow
                    mark={<LinkIcon link={link} />}
                    markAtTitle
                    title={title({}, 'inherit')}
                    subtitle={<Box component="span" sx={{ display: 'flex', alignItems: 'center', columnGap: 0.75, minWidth: 0 }}>{partSpans(true)}{stale}</Box>}
                    // Short, as the Library's: the pane is narrow and the title needs the room.
                    meta={link.state === 'open' && !link.last_error && age ? <span title={`${t('links.readTitle')} · ${age}`}>{timeAgo(link.refreshed_at, i18n.language, true)}</span> : undefined}
                    end={actions || undefined}
                    trail={trail}
                    sx={{ py: 0.75 }}
                />
                {overlay}
            </Box>
        );
    }
    return (
        <Box {...rowProps} data-link-line={`${link.kind}-${link.number}`} sx={{ display: 'flex', alignItems: 'center', gap: 1, minHeight: 30, px: 1.25, minWidth: 0, ...revealSx }}>
            <Box component="span" sx={{ display: 'inline-flex', flexShrink: 0, '& svg': { mt: 0 } }}><LinkIcon link={link} /></Box>
            {cfg.kindName && <Box component="span" sx={{ width: linkRow.kindWidth, flexShrink: 0, color: 'text.secondary', whiteSpace: 'nowrap' }}>{t(link.kind === 'pr' ? 'strip.pr' : 'strip.issue')}</Box>}
            {/* The title keeps a readable width and the state wraps under it where the line is narrow (a phone, with its big touch buttons). */}
            <Box sx={{ flex: 1, minWidth: 0, display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 0.75, color: 'text.primary' }}>
                {title({ ...clip, flex: '1 1 7rem' })}
                {partSpans(true)}
                {stale}
            </Box>
            {actions}
            {overlay}
        </Box>
    );
}

/** The pill's look: the thread cards' issue/PR pills, `+N`, the composer's chips. */
/**
 * The card a pill shows on hover: the given links as `card` rows (Files
 * changed, refresh, details). Hover opens it for a look; `renderTrigger(open,
 * pin)` lets the pill pin it, and a click anywhere inside pins it too, so it
 * stays until a click outside while its buttons, their popovers and the diff
 * dialog are used. It sits just under the modal layer, so those open above it.
 */
export function LinkCardTip({ thread, links, renderTrigger }: { thread: Thread; links: ThreadLink[]; renderTrigger: (open: boolean, pin: () => void) => ReactElement }) {
    const [open, setOpen] = useState(false);
    const [pinned, setPinned] = useState(false);
    const close = () => { setOpen(false); setPinned(false); };
    const pin = () => { setPinned(true); setOpen(true); };
    return (
        <ClickAwayListener onClickAway={close}>
            <span style={{ display: 'inline-flex' }}>
                <Tooltip open={open} onOpen={() => setOpen(true)} onClose={() => { if (!pinned) setOpen(false); }} enterDelay={300} enterNextDelay={300}
                    title={<Box data-link-card sx={{ py: 0.25, width: panelWidth.peek, maxWidth: '100%', fontSize: fontSizes.sm, lineHeight: 1.4, color: 'text.secondary' }}>{links.map((l) => <LinkItem key={linkKey(l)} link={l} thread={thread} surface="card" />)}</Box>}
                    slotProps={{
                        popper: { sx: { zIndex: Z_INDEX.belowModal } },
                        tooltip: { onClick: (e: MouseEvent) => { stop(e); setPinned(true); }, onKeyDown: stop, sx: { bgcolor: 'background.paper', color: 'text.primary', boxShadow: elevation.floating, border: 1, borderColor: 'divider', maxWidth: 520, px: 0 } },
                    }}>
                    {renderTrigger(open, pin)}
                </Tooltip>
            </span>
        </ClickAwayListener>
    );
}

/** The words of an item in one line: "owner/repo#12 Title · Open · checks failing". */
const describe = (l: ThreadLink, t: (key: string) => string) => [`${l.repo}#${l.number} ${l.title}`, ...linkParts(l, t).map((p) => p.text)].join(' · ');

/**
 * One item as a pill: its kind and state in the icon's shape and colour, its
 * number, a red dot when it needs attention. A click opens it on GitHub. With
 * the thread, hovering it shows the item's details card, the same one every
 * row's hover and details button opens, with Files changed (an open PR with
 * readable changes), refresh, Open on GitHub and Copy link. The thread cards'
 * first pill and the composer strip's chips are these; `above` for a pill at
 * the bottom of the screen.
 */
export function LinkPill({ link, thread, above = false }: { link: ThreadLink; thread?: Thread; above?: boolean }) {
    const { t } = useTranslation('projects');
    const [files, setFiles] = useState(false);
    const ref = useLinkRef(thread?.links)(link);
    const words = describe(link, t);
    const resolve = useResolveConflicts(thread, link);
    const peek = useLinkPeek(link, thread?.id, above, {
        onFiles: thread && canShowFiles(link) ? () => setFiles(true) : undefined,
        onResolve: canResolveConflicts(thread, link) ? resolve.start : undefined,
    });
    const el = (
        <Box component="a" {...(thread ? peek.row : {})} href={href(link)} target="_blank" rel="noopener noreferrer" title={thread ? undefined : words} aria-label={words}
            data-link-pill={`${link.kind}-${link.number}`} onClick={stop} onKeyDown={stop} sx={pill}>
            <LinkIcon link={link} />{ref}
            {linkTrouble(link) && <Box component="span" aria-hidden sx={{ width: 6, height: 6, borderRadius: '50%', bgcolor: (th) => colorOf(th, 'error') }} />}
        </Box>
    );
    if (!thread) return el;
    // The card and the diff are portals: what is clicked in them must not reach the row the pill sits in.
    return (
        <Box component="span" onClick={stop} onKeyDown={stop} sx={{ display: 'inline-flex' }}>
            {el}
            {peek.overlay}
            {files && <PrDiffDialog thread={thread} link={link} open onClose={() => setFiles(false)} />}
            {resolve.confirm}
        </Box>
    );
}

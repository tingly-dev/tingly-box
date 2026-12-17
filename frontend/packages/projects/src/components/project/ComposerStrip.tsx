import { useState } from 'react';
import { Box, Link } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread, ThreadLink } from '../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { colorOf, keyParts, LinkIcon, stripLinks } from './linkView';
import { peekRowSx, useLinkPeek } from './useLinkPeek';
import { FilesButton } from './LinksCard';
import { canShowFiles, PrDiffDialog } from './PrDiffDialog';
import { radius } from '@tingly/ui/theme/radius';
import { mobile } from '@tingly/ui/theme/mobile';
import { DisclosureRow } from '../common/Disclosure';
import { useGroupFolds } from '../../hooks/useGroupFolds';
import { useElementWidth } from '../../hooks/useElementWidth';
import { pill } from './ThreadLinkPills';

const clip = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 } as const;
const ROW_H = 30;

/** One fact on its own line: icon, name, value, and its action at the end. */
function Row({ icon, name, children, action, boxProps }: { icon: React.ReactNode; name: string; children: React.ReactNode; action?: React.ReactNode; boxProps?: object }) {
    return (
        <Box {...boxProps} sx={{ display: 'flex', alignItems: 'center', gap: 1, minHeight: ROW_H, px: 1.25, minWidth: 0, '& > svg': { fontSize: 15, flexShrink: 0, color: 'text.secondary' }, ...(boxProps ? peekRowSx : {}) }}>
            {icon}
            <Box component="span" sx={{ width: 84, flexShrink: 0, color: 'text.secondary', whiteSpace: 'nowrap' }}>{name}</Box>
            <Box sx={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center', gap: 0.75, color: 'text.primary' }}>{children}</Box>
            {action}
        </Box>
    );
}

const linkKey = (l: ThreadLink) => `${l.repo}/${l.kind}/${l.number}`;

/** One of the thread's issues or PRs as a line of the strip: number and title as a link to GitHub, where it stands, and the refresh and details buttons. */
function LinkLine({ link, thread }: { link: ThreadLink; thread: Thread }) {
    const { t } = useTranslation('projects');
    const [files, setFiles] = useState(false);
    const threadId = thread.id;
    // The strip sits above the message box, at the bottom of the screen: the details open upward.
    const peek = useLinkPeek(link, threadId, true);
    return (
        <Row icon={<Box component="span" sx={{ display: 'inline-flex', '& svg': { mt: 0 } }}><LinkIcon link={link} /></Box>} name={t(link.kind === 'pr' ? 'strip.pr' : 'strip.issue')}
            action={canShowFiles(link) ? <Box sx={{ display: 'flex', alignItems: 'center' }}><FilesButton link={link} onClick={() => setFiles(true)} />{peek.actions}</Box> : peek.actions} boxProps={peek.row}>
            {/* The title keeps a readable width and the state wraps under it where the strip is narrow (a phone, with its big touch buttons). */}
            <Box sx={{ flex: 1, minWidth: 0, display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 0.75 }}>
                <Link href={link.url.startsWith('https://') ? link.url : undefined} target="_blank" rel="noopener noreferrer" underline="hover" color="text.primary" title={`${link.repo}#${link.number} ${link.title}`}
                    sx={{ ...clip, flex: '1 1 7rem' }}>
                    #{link.number} {link.title}
                </Link>
                {keyParts(link, t).map((part) => <Box key={part.text} component="span" sx={{ flexShrink: 0, color: (theme) => colorOf(theme, part.tone) }}>{part.text}</Box>)}
            </Box>
            {peek.overlay}
            {files && <PrDiffDialog thread={thread} link={link} open onClose={() => setFiles(false)} />}
        </Row>
    );
}

interface Props {
    thread: Thread;
    /** The controls of the row above the message box (the message-detail switch), at its right end. */
    trailing?: React.ReactNode;
}

const openPrsOf = (links: ThreadLink[]) => links.filter((l) => l.kind === 'pr' && l.state === 'open');
const brokenOf = (openPrs: ThreadLink[]) => openPrs.some((l) => l.ci === 'failing' || l.merge_state === 'conflicts');

/** The red dot of an open PR with failing checks or conflicts. */
function NeedsLookDot({ size }: { size: number }) {
    const { t } = useTranslation('projects');
    return <Box component="span" role="img" aria-label={t('strip.needsLook')} title={t('strip.needsLook')} sx={{ width: size, height: size, borderRadius: '50%', flexShrink: 0, bgcolor: 'error.main' }} />;
}

/** The folded strip's one-line summary: how many are listed, how many PRs are open, and a red dot when one of those has failing checks or conflicts. */
function Summary({ links }: { links: ThreadLink[] }) {
    const { t } = useTranslation('projects');
    const openPrs = openPrsOf(links);
    return (
        <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, fontWeight: 400, minWidth: 0 }}>
            <span>{links.length}</span>
            {openPrs.length > 0 && <span>· {t('strip.openPrs', { count: openPrs.length })}</span>}
            {brokenOf(openPrs) && <NeedsLookDot size={8} />}
        </Box>
    );
}

/**
 * The same summary as the thread cards' pills: "Issues & PRs · 2" and
 * "1 open PR" with the red dot. Each one opens and closes the list. `measure`
 * draws an inert copy, only to read how wide the chips are.
 */
function Chips({ links, open, onToggle, measure }: { links: ThreadLink[]; open: boolean; onToggle?: () => void; measure?: boolean }) {
    const { t } = useTranslation('projects');
    const openPrs = openPrsOf(links);
    const chip = (key: string, label: string, dot: boolean) => measure ? (
        <Box key={key} component="span" sx={pill}>{label}{dot && <Box component="span" sx={{ width: 6, height: 6 }} />}</Box>
    ) : (
        <Box key={key} component="button" type="button" data-strip-chip={key} aria-expanded={open} aria-controls="composer-strip-body" onClick={onToggle}
            sx={{ font: 'inherit', bgcolor: 'transparent', ...pill, ...(open ? { borderColor: 'text.disabled', color: 'text.primary' } : {}) }}>
            {label}{dot && <NeedsLookDot size={6} />}
        </Box>
    );
    return (
        <>
            {chip('all', t('links.titleCount', { count: links.length }), false)}
            {openPrs.length > 0 && chip('open', t('strip.openPrs', { count: openPrs.length }), brokenOf(openPrs))}
        </>
    );
}

const GAP = 8;

/**
 * The thread's issues and PRs, right above the message box, in one of two
 * shapes picked by measured width (not the screen's):
 *
 * - chips: where the chips and the row's controls fit side by side on one
 *   line, the chips sit at the left of that row and open the list below it,
 *   folded by default;
 * - strip: otherwise, a panel of its own under the controls, whose title row
 *   folds it to one summary line (open by default).
 *
 * Either way the list is the same: one line each, all of them, scrolling inside
 * a capped height so many links never crowd out the conversation. The fold
 * choice is kept per shape for the browser, not per thread. Where the thread
 * runs is the details rail's, and how it treats its questions is a picker in
 * the message box: this panel repeats neither. Without a link it is not there.
 */
export function ComposerStrip({ thread, trailing }: Props) {
    const { t } = useTranslation('projects');
    const [folds, setFolds] = useGroupFolds('composer-strip');
    const row = useElementWidth<HTMLDivElement>();
    const chipsBox = useElementWidth<HTMLSpanElement>();
    const trailingBox = useElementWidth<HTMLDivElement>();
    const links = stripLinks(thread.links);
    const controls = trailing ? <Box ref={trailingBox.ref} data-measure="trailing" sx={{ flexShrink: 0 }}>{trailing}</Box> : null;
    if (links.length === 0) return controls && <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>{controls}</Box>;

    // Chips when the row holds them and the controls with a gap between; before the first measure (and in jsdom) the strip.
    const chipMode = row.width > 0 && chipsBox.width > 0 && row.width >= chipsBox.width + (trailing ? GAP + trailingBox.width : 0);
    const open = chipMode ? folds.chips === false : !folds.links;
    const toggle = () => setFolds([chipMode ? 'chips' : 'links'], open);
    const list = open && (
        <Box id="composer-strip-body" sx={{ maxHeight: `calc(${ROW_H}px * 5.5)`, overflowY: 'auto' }}>
            {links.map((l) => <LinkLine key={linkKey(l)} link={l} thread={thread} />)}
        </Box>
    );
    const panelSx = { mb: 0.75, py: 0.5, borderRadius: radius.card, bgcolor: 'action.hover', fontSize: fontSizes.sm, lineHeight: 1.4, color: 'text.secondary', overflow: 'hidden' } as const;

    return (
        <Box ref={row.ref} data-measure="row" sx={{ position: 'relative' }}>
            {/* An inert copy of the chips, read for their natural width whichever shape shows. */}
            <Box ref={chipsBox.ref} component="span" data-measure="chips" aria-hidden
                sx={{ position: 'absolute', visibility: 'hidden', pointerEvents: 'none', display: 'inline-flex', gap: 0.75, whiteSpace: 'nowrap' }}>
                <Chips links={links} open={false} measure />
            </Box>
            {chipMode ? (
                <>
                    <Box data-testid="composer-strip" data-shape="chips" role="group" aria-label={t('strip.title')}
                        sx={{ display: 'flex', alignItems: 'center', gap: 0.75, pb: 0.5, minHeight: 30 }}>
                        <Chips links={links} open={open} onToggle={toggle} />
                        <Box sx={{ flex: 1, minWidth: GAP }} />
                        {controls && <Box sx={{ display: 'flex', '& > * > *': { pb: 0 } }}>{controls}</Box>}
                    </Box>
                    {list && <Box sx={panelSx}>{list}</Box>}
                </>
            ) : (
                <>
                    {controls && <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>{controls}</Box>}
                    <Box data-testid="composer-strip" data-shape="strip" sx={panelSx}>
                        <DisclosureRow open={open} onToggle={toggle} variant="header" aria-controls="composer-strip-body"
                            sx={{ px: 1.25, py: 0, minHeight: ROW_H, fontWeight: 600, '@media (pointer: coarse)': { minHeight: mobile.tapMin } }}>
                            <span>{t('strip.title')}</span>
                            {!open && <Summary links={links} />}
                        </DisclosureRow>
                        {list}
                    </Box>
                </>
            )}
        </Box>
    );
}

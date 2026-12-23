import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread, ThreadLink } from '../../client';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { linkKey, stripLinks } from './linkView';
import { radius } from '@tingly/ui/theme/radius';
import { mobile } from '@tingly/ui/theme/mobile';
import { DisclosureChevron, DisclosureRow } from '../common/Disclosure';
import { ViewList } from '../icons';
import { useGroupFolds } from '../../hooks/useGroupFolds';
import { useElementWidth } from '../../hooks/useElementWidth';
import { LinkItem, LinkPill, pill } from './LinkItem';

const ROW_H = 30;

interface Props {
    /** The thread whose issues and PRs the row lists; without it the row holds only `leading` and the controls (the coordinator's). */
    thread?: Thread;
    /** The controls of the row above the message box (the message-detail switch), at its right end. */
    trailing?: React.ReactNode;
    /** Pills before the links (the coordinator's context, files, schedules and settings), in the links' pill style. */
    leading?: React.ReactNode;
    /** What one of the leading pills opened, in the strip's panel under the row. */
    below?: React.ReactNode;
}

/** The folded strip's one-line summary: how many are listed, how many PRs are open, and a red dot when one of those has failing checks or conflicts. */
function Summary({ links }: { links: ThreadLink[] }) {
    const { t } = useTranslation('projects');
    const openPrs = links.filter((l) => l.kind === 'pr' && l.state === 'open');
    const broken = openPrs.some((l) => l.ci === 'failing' || l.merge_state === 'conflicts');
    return (
        <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, fontWeight: 400, minWidth: 0 }}>
            <span>{links.length}</span>
            {openPrs.length > 0 && <span>· {t('strip.openPrs', { count: openPrs.length })}</span>}
            {broken && <Box component="span" role="img" aria-label={t('strip.needsLook')} title={t('strip.needsLook')} sx={{ width: 8, height: 8, borderRadius: '50%', flexShrink: 0, bgcolor: 'error.main' }} />}
        </Box>
    );
}

const GAP = 8;

/**
 * The thread's issues and PRs, right above the message box, in one of two
 * shapes picked by measured width (not the screen's):
 *
 * - chips: where every link as a chip (the thread rows' pill: kind and state
 *   in the icon, `#number`, a red dot when it needs a look; opens it on
 *   GitHub), a leading list chip and the row's controls fit side by side on
 *   one line, they sit at the left of that row and take no line of their own.
 *   The list chip opens the strip's full list under the row (folded by
 *   default);
 * - strip: otherwise, a panel of its own under the controls, one line per
 *   link, whose title row folds it to one summary line (kept for the browser,
 *   not per thread), scrolling inside a capped height so many links never
 *   crowd out the conversation.
 *
 * Where the thread runs is the details rail's, and how it treats its
 * questions is a picker in the message box: this panel repeats neither.
 * Without a link it is not there.
 *
 * Every session's row above its box is this one (pills, the conversation,
 * the controls under the box: `.design/coordinator-composer-status.md`):
 * `leading` pills (the coordinator's) come before the links, and `below` is
 * what one of them opened, in the same panel as the links' list.
 */
export function ComposerStrip({ thread, trailing, leading, below }: Props) {
    const { t } = useTranslation('projects');
    const [folds, setFolds] = useGroupFolds('composer-strip');
    const { ref: rowRef, width: rowWidth } = useElementWidth<HTMLDivElement>();
    const { ref: chipsRef, width: chipsWidth } = useElementWidth<HTMLSpanElement>();
    const { ref: trailingRef, width: trailingWidth } = useElementWidth<HTMLDivElement>();
    const links = stripLinks(thread?.links);
    const controls = trailing ? <Box ref={trailingRef} data-measure="trailing" sx={{ flexShrink: 0 }}>{trailing}</Box> : null;
    const panelSx = { mb: 0.75, py: 0.5, borderRadius: radius.card, bgcolor: 'action.hover', fontSize: fontSizes.sm, lineHeight: 1.4, color: 'text.secondary', overflow: 'hidden' } as const;
    const belowPanel = below && <Box sx={{ ...panelSx, py: 0 }}>{below}</Box>;
    if (!thread || links.length === 0) {
        if (!leading) return controls && <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>{controls}</Box>;
        // The pills and the controls share one line; where they do not fit, the controls go to the next, still at the right.
        return (
            <Box data-testid="composer-strip" data-shape="pills">
                <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1, rowGap: 0.25, pb: 0.5, minHeight: ROW_H }}>
                    <Box role="group" sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, minWidth: 0 }}>{leading}</Box>
                    {controls && <Box sx={{ display: 'flex', ml: 'auto', '& > * > *': { pb: 0 } }}>{controls}</Box>}
                </Box>
                {belowPanel}
            </Box>
        );
    }

    // Chips when the row holds them all and the controls with a gap between; before the first measure (and in jsdom) the strip.
    const chipMode = rowWidth > 0 && chipsWidth > 0 && rowWidth >= chipsWidth + (trailing ? GAP + trailingWidth : 0);
    // The chips' list folds by default (the chips already say what is there); the strip's opens by default. Each choice is kept for the browser.
    const open = chipMode ? folds.chips === false : !folds.links;
    const toggle = () => setFolds([chipMode ? 'chips' : 'links'], open);
    const list = open && (
        <Box id="composer-strip-body" sx={{ maxHeight: `calc(${ROW_H}px * 5.5)`, overflowY: 'auto' }}>
            {links.map((l) => <LinkItem key={linkKey(l)} link={l} thread={thread} surface="strip" />)}
        </Box>
    );
    // The leading chip opens the full list, with each link's Files changed, refresh and details.
    const listChip = (measure: boolean) => (
        <Box component={measure ? 'span' : 'button'} type={measure ? undefined : 'button'} data-strip-list={measure ? undefined : ''}
            aria-label={measure ? undefined : t('links.titleCount', { count: links.length })} aria-expanded={measure ? undefined : open} aria-controls={measure ? undefined : 'composer-strip-body'}
            title={measure ? undefined : t('strip.title')} onClick={measure ? undefined : toggle}
            sx={{ font: 'inherit', bgcolor: 'transparent', ...pill, ...(open && !measure ? { borderColor: 'text.disabled', color: 'text.primary' } : {}) }}>
            <ViewList />{links.length}<DisclosureChevron open={open} fontSize={13} />
        </Box>
    );
    const chips = links.map((l) => <LinkPill key={linkKey(l)} link={l} thread={thread} above />);

    return (
        <Box ref={rowRef} data-measure="row" sx={{ position: 'relative' }}>
            {/* An inert copy of the chips, read for their natural width whichever shape shows. */}
            <Box ref={chipsRef} component="span" data-measure="chips" aria-hidden inert
                sx={{ position: 'absolute', visibility: 'hidden', pointerEvents: 'none', display: 'inline-flex', gap: 0.5, whiteSpace: 'nowrap' }}>
                {leading}{listChip(true)}{chips}
            </Box>
            {chipMode ? (
                <>
                    <Box data-testid="composer-strip" data-shape="chips" sx={{ display: 'flex', alignItems: 'center', gap: 0.5, pb: 0.5, minHeight: ROW_H }}>
                        {leading && <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>{leading}</Box>}
                        <Box role="group" aria-label={t('strip.title')} sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>{listChip(false)}{chips}</Box>
                        <Box sx={{ flex: 1, minWidth: GAP }} />
                        {controls && <Box sx={{ display: 'flex', '& > * > *': { pb: 0 } }}>{controls}</Box>}
                    </Box>
                    {list && <Box sx={panelSx}>{list}</Box>}
                    {belowPanel}
                </>
            ) : (
                <>
                    {(controls || leading) && (
                        <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1, rowGap: 0.25 }}>
                            {leading && <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, pb: 0.5 }}>{leading}</Box>}
                            {controls && <Box sx={{ display: 'flex', ml: 'auto' }}>{controls}</Box>}
                        </Box>
                    )}
                    {belowPanel}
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

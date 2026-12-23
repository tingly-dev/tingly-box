import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../client';
import { linkKey, stripLinks } from './linkView';
import { ChevronLeft, ChevronRight, ViewList } from '../icons';
import { useGroupFolds } from '../../hooks/useGroupFolds';
import { LinkPill, pill } from './LinkItem';

const ROW_H = 30;

interface Props {
    /** The thread whose issues and PRs the row shows; without it the row holds only `leading` and the controls (the coordinator's). */
    thread?: Thread;
    /** The controls of the row above the message box (the message-detail switch), at its right end. */
    trailing?: React.ReactNode;
    /** Pills before the links (the coordinator's), in the links' pill style. */
    leading?: React.ReactNode;
}

/**
 * The row right above every session's message box (pills, the conversation,
 * the controls under the box: `.design/coordinator-composer-status.md`):
 * pills at the left, the row's controls (the message-detail switch) at the
 * right, wrapping to further lines where they do not fit.
 *
 * A thread's pills are its issues and PRs, every one shown (the thread rows'
 * pill: kind and state in the icon, `#number`, a red dot when it needs a
 * look; a hover card with its details; opens it on GitHub), after a count
 * pill that folds them away and back (shown by default, kept per browser).
 * The coordinator's pills come in as `leading`. Where the thread runs is the
 * details rail's, and how it treats its questions is a picker in the message
 * box: the row repeats neither.
 */
export function ComposerStrip({ thread, trailing, leading }: Props) {
    const { t } = useTranslation('projects');
    const [folds, setFolds] = useGroupFolds('composer-strip');
    const links = stripLinks(thread?.links);
    if (links.length === 0 && !leading) return trailing ? <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>{trailing}</Box> : null;
    const open = !folds.pills;
    return (
        <Box data-testid="composer-strip" sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1, rowGap: 0.25, pb: 0.5, minHeight: ROW_H }}>
            <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                {leading}
                {links.length > 0 && (
                    <Box role="group" aria-label={t('strip.title')} sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                        <Box component="button" type="button" onClick={() => setFolds(['pills'], open)}
                            aria-label={t('links.titleCount', { count: links.length })} aria-expanded={open} title={t('strip.title')}
                            sx={{ font: 'inherit', bgcolor: 'transparent', ...pill }}>
                            {/* Shown, the arrow points back to fold them in; folded, it points out to show them. */}
                            <ViewList />{links.length}{open ? <ChevronLeft /> : <ChevronRight />}
                        </Box>
                        {open && links.map((l) => <LinkPill key={linkKey(l)} link={l} thread={thread} above />)}
                    </Box>
                )}
            </Box>
            {trailing && <Box sx={{ display: 'flex', ml: 'auto', '& > * > *': { pb: 0 } }}>{trailing}</Box>}
        </Box>
    );
}

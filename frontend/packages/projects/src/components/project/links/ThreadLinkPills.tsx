import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../../client';
import { colorOf, linkTrouble, stop, stripLinks } from './linkView';
import { LinkCardTip, LinkPill, pill } from './LinkItem';

/**
 * A thread's issues and PRs on its card (the Overview's boards, the band's
 * columns), compact: the first one (an open PR before an open issue before
 * what finished, as the composer strip orders them) as a pill with its own
 * card, the rest behind `+N`, whose card lists them all; a click on `+N` pins
 * that card. Read from `Thread.links`, which the thread list and its live
 * events already carry: no request of its own. Nothing without a link.
 */
export function ThreadLinkPills({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    const list = stripLinks(thread.links);
    if (list.length === 0) return null;
    const [first, ...rest] = list;
    const more = rest.length > 0 && (
        <LinkCardTip thread={thread} links={list} renderTrigger={(open, pin) => (
            <Box component="button" type="button" aria-label={t('links.titleCount', { count: list.length })} aria-expanded={open}
                data-link-more onClick={(e: React.MouseEvent) => { stop(e); pin(); }} onKeyDown={stop}
                sx={{ font: 'inherit', bgcolor: 'transparent', ...pill }}>
                +{rest.length}
                {rest.some(linkTrouble) && <Box component="span" aria-hidden sx={{ width: 6, height: 6, borderRadius: '50%', bgcolor: (th) => colorOf(th, 'error') }} />}
            </Box>
        )} />
    );
    return (
        <>
            <LinkPill link={first} thread={thread} />
            {more}
        </>
    );
}

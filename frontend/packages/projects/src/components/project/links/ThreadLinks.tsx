import { useState } from 'react';
import { Box, Link } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { ThreadLink } from '../../../client';
import { linkKey, stop, stripLinks, subRowsSx } from './linkView';
import { LinkItem } from './LinkItem';

/** Items a thread's list row shows before folding the rest; a fold that would hide a single item is no fold. */
const ROWS_SHOWN = 3;

/**
 * A thread's issues and PRs under its row in the list view, one line each, as
 * the strip above the message box orders them (an open PR, then an open
 * issue, then what finished): kind/state icon, `#214 title` as a link to
 * GitHub, and where it stands (open or draft, checks, mergeability). The list
 * is where the whole picture is read, so nothing is folded into a pill; past
 * `ROWS_SHOWN` (and only when that hides two or more) the rest wait behind
 * "Show N more", which opens in place. Read from `Thread.links`, which the
 * thread list and its live events already carry: no request of its own.
 */
export function ThreadLinkRows({ links }: { links: ThreadLink[] | undefined }) {
    const { t } = useTranslation('projects');
    const [all, setAll] = useState(false);
    const list = stripLinks(links);
    if (list.length === 0) return null;
    const folds = list.length > ROWS_SHOWN + 1;
    const shown = folds && !all ? list.slice(0, ROWS_SHOWN) : list;
    return (
        <Box data-link-rows onClick={stop} onKeyDown={stop} sx={subRowsSx}>
            {shown.map((l) => <LinkItem key={linkKey(l)} link={l} surface="threadList" siblings={list} />)}
            {folds && (
                <Link component="button" type="button" underline="hover" color="text.secondary" aria-expanded={all} onClick={() => setAll((a) => !a)}
                    sx={{ minHeight: 24, fontSize: 'inherit' }}>
                    {all ? t('links.less') : t('links.more', { count: list.length - ROWS_SHOWN })}
                </Link>
            )}
        </Box>
    );
}

import { useState } from 'react';
import { Box, IconButton, Link, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread, ThreadLink } from '../../client';
import { DiffIcon } from '../icons';
import { colorOf, keyParts, LinkIcon } from './linkView';
import { peekRowSx, useLinkPeek } from './useLinkPeek';
import { canShowFiles, PrDiffDialog } from './PrDiffDialog';

const clip = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 } as const;
const ROW_H = 30;

/** The button that opens a PR's changes, beside its refresh and details buttons. */
export function FilesButton({ link, onClick }: { link: ThreadLink; onClick: () => void }) {
    const { t } = useTranslation('projects');
    return (
        <Tooltip title={t('links.files')}>
            <IconButton size="small" aria-label={t('links.filesOf', { ref: `${link.repo}#${link.number}` })} onClick={onClick}
                sx={{ p: 0.25, color: 'text.secondary', '@media (pointer: coarse)': { minWidth: 36, minHeight: 36 } }}>
                <DiffIcon sx={{ fontSize: 16 }} />
            </IconButton>
        </Tooltip>
    );
}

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

/**
 * One of a thread's issues or PRs as a line: number and title as a link to
 * GitHub, where it stands, and the Files changed, refresh and details buttons.
 * The composer strip's list and the thread pills' `+N` card both draw these.
 * `above` opens the details upward, for a list at the bottom of the screen.
 */
export function LinkLine({ link, thread, above = false }: { link: ThreadLink; thread: Thread; above?: boolean }) {
    const { t } = useTranslation('projects');
    const [files, setFiles] = useState(false);
    const peek = useLinkPeek(link, thread.id, above);
    return (
        <Row icon={<Box component="span" sx={{ display: 'inline-flex', '& svg': { mt: 0 } }}><LinkIcon link={link} /></Box>} name={t(link.kind === 'pr' ? 'strip.pr' : 'strip.issue')}
            action={canShowFiles(link) ? <Box sx={{ display: 'flex', alignItems: 'center' }}><FilesButton link={link} onClick={() => setFiles(true)} />{peek.actions}</Box> : peek.actions} boxProps={peek.row}>
            {/* The title keeps a readable width and the state wraps under it where the line is narrow (a phone, with its big touch buttons). */}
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

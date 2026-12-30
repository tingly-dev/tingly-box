import type { ReactNode } from 'react';
import { Box, Button, IconButton, Link, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import type { ThreadLink } from '../../../client';
import { CopyIconButton } from '@tingly/ui';
import { mobile } from '@tingly/ui/theme/mobile';
import { timeAgo } from '../../../utils/format';
import { Close, DiffIcon, OpenInNew, Refresh, Spinner, Warning } from '../../icons';
import { colorOf, LinkIcon, spin, type Tone } from './linkView';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { fontWeights } from '@tingly/ui/theme/text';

/** The utilities' icon buttons: quiet, as on the rows, and a full tap target on touch. */
const iconSx = { p: 0.5, color: 'text.secondary', '@media (pointer: coarse)': { minWidth: mobile.tapMin, minHeight: mobile.tapMin } } as const;

const isHttps = (url: string | undefined): url is string => !!url && url.startsWith('https://');

/** Where an item stands as one word: open, draft, merged or closed. */
function stateWord(link: ThreadLink, t: (key: string) => string): { text: string; tone: Tone } {
    if (link.state === 'merged') return { text: t('links.merged'), tone: 'info' };
    if (link.state === 'closed') return { text: t('links.closed'), tone: 'muted' };
    return link.draft ? { text: t('links.draft'), tone: 'muted' } : { text: t('links.open'), tone: 'success' };
}

function Field({ label, children }: { label: string; children: ReactNode }) {
    return (
        <>
            <Typography component="dt" sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{label}</Typography>
            <Typography component="dd" sx={{ m: 0, minWidth: 0, fontSize: fontSizes.sm, color: 'text.primary', overflowWrap: 'anywhere' }}>{children}</Typography>
        </>
    );
}

/**
 * What a row cannot hold, and only what a person acts on: the full title, the PR head, the
 * checks (the failing ones by name), the merge state and when GitHub was last
 * read. A field the record does not have yet is left out, never shown as
 * unknown. Its actions: Files changed and Resolve conflicts as labelled
 * buttons, then the row's refresh plus the two a row has no room for (open on
 * GitHub, copy the link) as icon buttons with tooltips.
 */
export function LinkDetails({ link, busy, outcome, onRefresh, onFiles, onResolve, fill = false }: { link: ThreadLink; busy: boolean; outcome: string; onRefresh?: () => void; /** Opens the PR's changes; given where they can be read. */ onFiles?: () => void; /** Opens the confirmation that hands the PR's conflicts to its thread; given where that can be done. */ onResolve?: () => void; /** Take the width of the sheet it is in, instead of a popover's. */ fill?: boolean }) {
    const { t, i18n } = useTranslation('projects');
    const state = stateWord(link, t);
    const checks = link.checks;
    const counts = checks && [
        checks.failing > 0 && { text: t('links.checkFailing', { count: checks.failing }), tone: 'error' as Tone },
        checks.pending > 0 && { text: t('links.checkPending', { count: checks.pending }), tone: 'warning' as Tone },
        checks.passing > 0 && { text: t('links.checkPassing', { count: checks.passing }), tone: 'success' as Tone },
    ].filter((c): c is { text: string; tone: Tone } => !!c);
    const mergeText = link.merge_state && t(`links.merge.${link.merge_state}`);
    const open = link.state === 'open' && link.kind === 'pr';
    const read = timeAgo(link.refreshed_at, i18n.language);

    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, p: 1.5, width: fill ? '100%' : 380, maxWidth: '100%', boxSizing: 'border-box' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
                <LinkIcon link={link} />
                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{link.repo}#{link.number}</Typography>
                <Box sx={{ flex: 1 }} />
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: fontWeights.semibold, color: (theme) => colorOf(theme, state.tone) }}>{state.text}</Typography>
            </Box>
            <Typography sx={{ fontSize: fontSizes.base, fontWeight: fontWeights.semibold, color: 'text.primary', overflowWrap: 'anywhere' }}>{link.title}</Typography>
            <Box component="dl" sx={{ m: 0, display: 'grid', gridTemplateColumns: 'max-content 1fr', columnGap: 1.5, rowGap: 0.5 }}>
                {link.kind === 'pr' && link.head && (
                    <Field label={t('links.branch')}>
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
                            <Box component="code" sx={{ fontFamily: fontMono, minWidth: 0 }}>{link.head}</Box>
                            <CopyIconButton value={link.head} label={t('links.copyBranch')} copiedLabel={t('links.copied')} iconSize={16} sx={iconSx} />
                        </Box>
                    </Field>
                )}
                {open && counts && counts.length > 0 && (
                    <Field label={t('links.checks')}>
                        <Box component="span" sx={{ display: 'inline-flex', flexWrap: 'wrap', columnGap: 1 }}>
                            {counts.map((c) => <Box key={c.text} component="span" sx={{ color: (theme) => colorOf(theme, c.tone) }}>{c.text}</Box>)}
                        </Box>
                        {checks && checks.failed && checks.failed.length > 0 && (
                            <Box component="ul" aria-label={t('links.checkFailingList')} sx={{ m: 0, mt: 0.25, p: 0, listStyle: 'none' }}>
                                {checks.failed.map((c) => (
                                    <Box component="li" key={c.name} sx={{ display: 'flex', gap: 0.75, minWidth: 0 }}>
                                        <Close role="img" aria-label={t('links.checkFailingOne')} sx={{ fontSize: iconSize.xs, flexShrink: 0, mt: 0.25, color: (theme) => colorOf(theme, 'error') }} />
                                        {isHttps(c.url)
                                            ? <Link href={c.url} target="_blank" rel="noopener noreferrer" underline="hover" color="text.primary" sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{c.name}</Link>
                                            : <Box component="span" sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{c.name}</Box>}
                                    </Box>
                                ))}
                                {(checks.more ?? 0) > 0 && <Box component="li" sx={{ color: 'text.secondary' }}>{t('links.checksMore', { count: checks.more })}</Box>}
                            </Box>
                        )}
                    </Field>
                )}
                {open && mergeText && <Field label={t('links.merge.label')}>{mergeText}</Field>}
                <Field label={t('links.read')}>{read}</Field>
            </Box>
            {link.last_error && (
                <Typography role="alert" sx={{ fontSize: fontSizes.sm, color: (theme) => colorOf(theme, 'warning'), overflowWrap: 'anywhere' }}>{t('links.stale', { age: read })} — {link.last_error}</Typography>
            )}
            {/* One line: what a person does with the PR as labelled buttons on the left, the utilities as the rows' icon buttons on the right, so the line keeps its shape whichever of them are there. Too narrow for both (a phone's sheet), the icons drop to a line of their own, still on the right. */}
            <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1, rowGap: 0.5, pt: 0.5, borderTop: 1, borderColor: 'divider' }}>
                {onFiles && (
                    <Button size="small" onClick={onFiles} startIcon={<DiffIcon fontSize="small" />} sx={{ flexShrink: 0, whiteSpace: 'nowrap' }}>{t('links.files')}</Button>
                )}
                {onResolve && (
                    <Button size="small" onClick={onResolve} aria-haspopup="dialog" aria-label={t('links.conflict.resolveLabel', { number: link.number })} startIcon={<Warning fontSize="small" />} sx={{ flexShrink: 0, whiteSpace: 'nowrap' }}>{t('links.conflict.resolve')}</Button>
                )}
                <Box sx={{ display: 'flex', alignItems: 'center', ml: 'auto', flexShrink: 0 }}>
                    {onRefresh && (
                        <Tooltip title={t('links.refresh')}>
                            {/* A disabled button fires no events: the span keeps the tooltip working while it refreshes. */}
                            <span>
                                <IconButton size="small" onClick={onRefresh} disabled={busy} aria-busy={busy} aria-label={busy ? t('links.refreshing') : t('links.refresh')} sx={iconSx}>
                                    {busy ? <Spinner sx={{ fontSize: iconSize.md, animation: `${spin} 1s linear infinite` }} /> : <Refresh sx={{ fontSize: iconSize.md }} />}
                                </IconButton>
                            </span>
                        </Tooltip>
                    )}
                    {isHttps(link.url) && (
                        <Tooltip title={t('links.openOnGitHub')}>
                            <IconButton size="small" component="a" href={link.url} target="_blank" rel="noopener noreferrer" aria-label={t('links.openOnGitHub')} sx={iconSx}>
                                <OpenInNew sx={{ fontSize: iconSize.md }} />
                            </IconButton>
                        </Tooltip>
                    )}
                    {isHttps(link.url) && (
                        <CopyIconButton value={link.url} label={t('links.copyLink')} copiedLabel={t('links.copied')} iconSize={18} sx={iconSx} />
                    )}
                </Box>
            </Box>
            {outcome && <Typography role="status" sx={{ mt: -0.5, fontSize: fontSizes.sm, color: 'text.secondary', textAlign: 'right' }}>{outcome}</Typography>}
        </Box>
    );
}

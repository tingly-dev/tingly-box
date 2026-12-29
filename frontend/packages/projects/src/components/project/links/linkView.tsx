import { keyframes, type Theme } from '@mui/material/styles';
import { getReadableAccent, type StatusTone } from '@tingly/ui/theme/status';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { ThreadLink } from '../../../client';
import { useReferences } from '../../../transcript/ReferenceLink';
import { IssueOpened, Merge, PullRequest } from '../../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';

export type Tone = Extract<StatusTone, 'success' | 'info' | 'warning' | 'error' | 'muted'>;

export interface Part {
    text: string;
    tone: Tone;
}

export const colorOf = (theme: Theme, tone: Tone) => (tone === 'muted' ? theme.palette.text.secondary : getReadableAccent(theme, tone));

/** Where an item stands: open, merged or closed, and for an open PR its draft
 * mark, checks and mergeability. Only what GitHub last said; a field it was
 * not asked about yet (a PR just opened) is left out, not shown as unknown. */
export function linkParts(link: ThreadLink, t: (key: string) => string): Part[] {
    const parts: Part[] = [];
    if (link.state === 'merged') return [{ text: t('links.merged'), tone: 'info' }];
    if (link.state === 'closed') return [{ text: t('links.closed'), tone: 'muted' }];
    parts.push({ text: link.draft ? t('links.draft') : t('links.open'), tone: link.draft ? 'muted' : 'success' });
    if (link.kind !== 'pr') return parts;
    if (link.ci === 'failing') parts.push({ text: t('links.checksFailing'), tone: 'error' });
    else if (link.ci === 'pending') parts.push({ text: t('links.checksPending'), tone: 'warning' });
    else if (link.ci === 'passing') parts.push({ text: t('links.checksPassing'), tone: 'success' });
    if (link.merge_state === 'conflicts') parts.push({ text: t('links.conflicts'), tone: 'error' });
    else if (link.merge_state === 'behind') parts.push({ text: t('links.behind'), tone: 'warning' });
    else if (link.merge_state === 'blocked') parts.push({ text: t('links.blocked'), tone: 'warning' });
    else if (link.merge_state === 'ready') parts.push({ text: t('links.ready'), tone: 'success' });
    return parts;
}

export function LinkIcon({ link }: { link: ThreadLink }) {
    const sx = { fontSize: 16, flexShrink: 0, mt: '2px' } as const;
    if (link.kind === 'issue') return <IssueOpened sx={{ ...sx, color: (theme) => colorOf(theme, link.state === 'open' ? 'success' : 'muted') }} />;
    if (link.state === 'merged') return <Merge sx={{ ...sx, color: (theme) => colorOf(theme, 'info') }} />;
    const tone: Tone = link.state === 'closed' ? 'error' : link.draft ? 'muted' : 'success';
    return <PullRequest sx={{ ...sx, color: (theme) => colorOf(theme, tone) }} />;
}

/** Text for screen readers only: the live region that says what a refresh did. */
export const visuallyHidden = {
    position: 'absolute', width: 1, height: 1, p: 0, m: '-1px', overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap', border: 0,
} as const;

/** The turn of a busy refresh icon. */
export const spin = keyframes`from { transform: rotate(0deg); } to { transform: rotate(360deg); }`;

/** A thread's links as the composer strip lists them: an open PR first, then an open issue, then what finished, each group newest first. */
export function stripLinks(links: ThreadLink[] | undefined): ThreadLink[] {
    const rank = (l: ThreadLink) => (l.state !== 'open' ? 2 : l.kind === 'pr' ? 0 : 1);
    return [...(links ?? [])].sort((a, b) => rank(a) - rank(b) || Date.parse(b.created_at) - Date.parse(a.created_at));
}

/** What to say of an item beside its number where space is short: where it stands without the plain "open" (an open item with nothing to flag says that). */
export function keyParts(link: ThreadLink, t: (key: string) => string): Part[] {
    const parts = linkParts(link, t);
    return link.state === 'open' && !link.draft && parts.length > 1 ? parts.slice(1) : parts;
}

/** Where an item stands, as the Issues & PRs list's second line says it: "Open" is left
 * out (the mark already says so), and what is wrong (failing checks,
 * conflicts, blocked, behind) comes last. */
export function rowParts(link: ThreadLink, t: (key: string) => string): Part[] {
    const parts = linkParts(link, t).filter((p) => !(link.state === 'open' && !link.draft && p.text === t('links.open')));
    const problems = new Set(['links.checksFailing', 'links.conflicts', 'links.blocked', 'links.behind'].map((k) => t(k)));
    const wrong = (p: { text: string }) => problems.has(p.text);
    return [...parts.filter((p) => !wrong(p)), ...parts.filter(wrong)];
}

/** One key per item, across the surfaces that list them. */
export const linkKey = (l: ThreadLink) => `${l.repo}/${l.kind}/${l.number}`;

/** What is wrong with an item that the user may have to act on: checks failing or a conflict. Draws as a red dot on its pill. */
export const linkTrouble = (l: ThreadLink) => l.state === 'open' && (l.ci === 'failing' || l.merge_state === 'conflicts');

// A row these lines sit in opens the thread: what is clicked here stays here.
export const stop = (e: { stopPropagation(): void }) => e.stopPropagation();

/** The block of lines under a list row (a thread's items, an item's threads): indented behind a rule. */
export const subRowsSx = { mt: 0.5, ml: 0.5, pl: 1, borderLeft: 1, borderColor: 'divider', fontSize: fontSizes.sm, lineHeight: 1.4 } as const;
/** One line of that block: a 14px mark, the name that clips, then where it stands. */
export const subRowSx = { display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 0.75, minWidth: 0, minHeight: 24, '& svg': { mt: 0, fontSize: iconSize.xs } } as const;

const sameRepo = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
const ownerOf = (repo: string) => repo.split('/')[0] ?? '';

/**
 * How an item is named beside its title: "#12" in the repository the reader is
 * in (`home`: the thread's, else the project's only one), "repo#12" in another
 * (or "owner/repo#12" under another owner), so a thread on one repository that
 * opened a PR in another never shows a bare "#13" for it. Without a home, the
 * name is qualified when `siblings` (the thread's links) are in several
 * repositories.
 */
export function linkRef(link: ThreadLink, home: string | undefined, siblings: readonly ThreadLink[] = []): string {
    const num = `#${link.number}`;
    if (!link.repo) return num;
    const qualify = home ? !sameRepo(home, link.repo) : siblings.some((l) => !sameRepo(l.repo, link.repo));
    if (!qualify) return num;
    const owner = ownerOf(link.repo).toLowerCase();
    const sameOwner = home ? ownerOf(home).toLowerCase() === owner : siblings.every((l) => ownerOf(l.repo).toLowerCase() === owner);
    return `${sameOwner ? link.repo.slice(link.repo.indexOf('/') + 1) : link.repo}${num}`;
}

/** linkRef among `siblings` (a thread's links), against the repository the page is in (the reference index's). */
export function useLinkRef(siblings?: readonly ThreadLink[]): (link: ThreadLink) => string {
    const { index } = useReferences();
    return (link) => linkRef(link, index.repo, siblings ?? []);
}

import { Box, Tooltip } from '@mui/material';
import { createContext, useContext, type MouseEvent, type ReactNode } from 'react';
import { emptyIndex, githubItem, githubLabel, type ReferenceIndex } from './references';

// What a message's references resolve against, and what they do: the page
// that shows the conversation (a project, a folder) provides it. Without a
// provider only what needs nothing from the page links: URLs, owner/repo#N.

export interface ReferenceHost {
    /** What text is read against; keep it stable (a new one parses every message again). */
    index: ReferenceIndex;
    /** Opens a thread of the project; without it a thread reference is plain text. */
    openThread?: (id: string) => void;
    /** Where a thread lives, for a middle click or "open in new tab". */
    threadHref?: (id: string) => string;
    /** What a pointer on a thread reference shows: its title and status. */
    threadCard?: (id: string) => ReactNode;
    /** The same for an issue or PR a thread recorded; nothing for others. */
    linkCard?: (repo: string, number: number) => ReactNode;
}

const ReferenceContext = createContext<ReferenceHost>({ index: emptyIndex });

export const ReferenceProvider = ({ value, children }: { value: ReferenceHost; children: ReactNode }) => (
    <ReferenceContext.Provider value={value}>{children}</ReferenceContext.Provider>
);

export const useReferences = () => useContext(ReferenceContext);

const plainText = (node: ReactNode): string => {
    if (typeof node === 'string' || typeof node === 'number') return String(node);
    if (Array.isArray(node)) return node.map(plainText).join('');
    return '';
};

// A card on hover, when there is something to say.
const Hover = ({ card, children }: { card: ReactNode; children: React.ReactElement }) => card
    ? <Tooltip title={card} placement="top" enterDelay={300} enterNextDelay={300} disableInteractive>{children}</Tooltip>
    : children;

// `safe`: targets a document may link to; everything else (javascript:,
// data:, file:, relative paths, anchors) loses its target and is shown as
// plain text, and the author's title is dropped.
const SAFE_URL = /^(https?|mailto):/i;

type LinkProps = { href?: string; title?: string; children?: ReactNode };

function Link({ href, title, children, safe }: LinkProps & { safe: boolean }) {
    const { index, linkCard } = useReferences();
    if (!href || (safe && !SAFE_URL.test(href))) return <span>{children}</span>;
    const item = githubItem(href);
    const label = item && plainText(children) === href ? githubLabel(href, index) : undefined;
    return (
        <Hover card={item && linkCard?.(item.repo, item.number)}>
            <a href={href} title={label ? href : safe ? undefined : title} target="_blank" rel="noopener noreferrer">{label ?? children}</a>
        </Hover>
    );
}

/**
 * A link in a message: opens in a new tab without opener or referrer
 * (DOMPurify has already dropped javascript: and data:), and a bare GitHub
 * issue or PR URL reads "PR #12" (this repository) or "owner/repo#12".
 */
export const MessageLink = (props: LinkProps) => <Link {...props} safe={false} />;
/** MessageLink for a `safe` document: http, https and mailto only. */
export const SafeLink = (props: LinkProps) => <Link {...props} safe />;

const threadSx = { color: 'primary.main', textDecoration: 'none', cursor: 'pointer', '&:hover': { textDecoration: 'underline' } } as const;

/** A <tb-ref> from referenceTokens: a thread of the project, or an issue or PR. */
export function ReferenceTag(props: { 'data-type'?: string; 'data-id'?: string; 'data-href'?: string; 'data-repo'?: string; 'data-number'?: string; children?: ReactNode }) {
    const { openThread, threadHref, threadCard, linkCard } = useReferences();
    const { children } = props;
    if (props['data-type'] === 'thread') {
        const id = props['data-id'] ?? '';
        if (!openThread) return <span>{children}</span>;
        const open = (e: MouseEvent) => {
            // A modified click opens the href where the browser would.
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
            e.preventDefault();
            openThread(id);
        };
        return (
            <Hover card={threadCard?.(id)}>
                <Box component="a" href={threadHref?.(id) ?? '#'} onClick={open} data-thread-ref={id} sx={threadSx}>{children}</Box>
            </Hover>
        );
    }
    const href = props['data-href'] ?? '';
    if (!href.startsWith('https://github.com/')) return <span>{children}</span>;
    return (
        <Hover card={linkCard?.(props['data-repo'] ?? '', Number(props['data-number']))}>
            <a href={href} title={`${props['data-repo']}#${props['data-number']}`} target="_blank" rel="noopener noreferrer">{children}</a>
        </Hover>
    );
}

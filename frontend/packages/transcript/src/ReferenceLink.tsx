import { Box, Tooltip } from '@mui/material';
import { createContext, useContext, type MouseEvent, type ReactNode } from 'react';
import { emptyIndex, githubItem, githubLabel, type ReferenceIndex } from './references';
import { libraryPathOf } from './libraryPaths';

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
    /** Shows a library file (library-relative path) in the Library; without it a library path is plain text. */
    openFile?: (path: string) => void;
    /**
     * A link the host opens itself (Tingly Design: a link to one of the
     * project's pages): what a click on `href` does, or null for an ordinary
     * link. Not asked in `safe` documents.
     */
    linkTarget?: (href: string) => { open: () => void; title?: string } | null;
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
    const { index, linkCard, openFile, linkTarget } = useReferences();
    // A link to a library file opens it in the Library, not in a new tab.
    const file = !safe && href && index.library && openFile ? libraryPathOf(href, index.library) : null;
    if (file) return <FileLink path={file}>{children}</FileLink>;
    const own = !safe && href && linkTarget ? linkTarget(href) : null;
    if (own) {
        const open = (e: MouseEvent) => {
            e.preventDefault();
            own.open();
        };
        return <Box component="a" href={href} onClick={open} title={own.title} data-host-link sx={threadSx}>{children}</Box>;
    }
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

/** A library file named in a message: a click shows it in the Library (and previews it). */
export function FileLink({ path, children }: { path: string; children?: ReactNode }) {
    const { openFile } = useReferences();
    if (!openFile) return <span>{children}</span>;
    const open = (e: MouseEvent) => {
        e.preventDefault();
        openFile(path);
    };
    return <Box component="a" href="#" onClick={open} title={path} data-library-path={path} sx={threadSx}>{children}</Box>;
}

/** A <tb-ref> from referenceTokens: a thread of the project, or an issue or PR. */
export function ReferenceTag(props: { 'data-type'?: string; 'data-id'?: string; 'data-path'?: string; 'data-href'?: string; 'data-repo'?: string; 'data-number'?: string; children?: ReactNode }) {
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
    if (props['data-type'] === 'file') return <FileLink path={props['data-path'] ?? ''}>{children}</FileLink>;
    const href = props['data-href'] ?? '';
    if (!href.startsWith('https://github.com/')) return <span>{children}</span>;
    return (
        <Hover card={linkCard?.(props['data-repo'] ?? '', Number(props['data-number']))}>
            <a href={href} title={`${props['data-repo']}#${props['data-number']}`} target="_blank" rel="noopener noreferrer">{children}</a>
        </Hover>
    );
}

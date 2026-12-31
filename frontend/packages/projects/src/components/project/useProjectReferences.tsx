import { useMemo, useRef } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread, ThreadLink } from '../../client';
import { buildIndex } from '@tingly/transcript/references';
import type { ReferenceHost } from '@tingly/transcript/ReferenceLink';
import { LinkIcon, linkParts } from './links/linkView';
import { ThreadStateMark } from './threads/threadStatus';

function ThreadCard({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    return (
        <Box sx={{ maxWidth: 320 }}>
            <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                <ThreadStateMark status={thread.status} queued={thread.queued} />
                <Typography variant="body2" sx={{ fontWeight: 500 }}>#{thread.seq} {thread.title}</Typography>
            </Stack>
            <Typography variant="caption" sx={{ opacity: 0.8 }}>{t(`overview.group.${thread.archived_at ? 'archived' : thread.status}`)}</Typography>
        </Box>
    );
}

function LinkCard({ link }: { link: ThreadLink }) {
    const { t } = useTranslation('projects');
    return (
        <Box sx={{ maxWidth: 320 }}>
            <Stack direction="row" spacing={0.75} sx={{ alignItems: 'flex-start' }}>
                <LinkIcon link={link} />
                <Typography variant="body2" sx={{ fontWeight: 500 }}>{link.repo}#{link.number} {link.title}</Typography>
            </Stack>
            <Typography variant="caption" sx={{ opacity: 0.8 }}>{linkParts(link, t).map((p) => p.text).join(' · ')}</Typography>
        </Box>
    );
}

/**
 * What a project page's messages resolve their references against
 * (transcript/references.ts): its threads, its GitHub repositories (`repos`,
 * owner/name by directory path, from the project's detail) and the issues and
 * PRs its threads recorded. `focus` is the thread the messages belong to: its
 * repository is the one an unqualified "PR #12" is in. The index is rebuilt
 * only when one of those changes, not on every status change, so messages are
 * not parsed again; the hover cards read the latest threads.
 */
export function useProjectReferences({ threads, repos, focus, openThread, threadHref, library, openFile }: {
    threads: readonly Thread[];
    /** The project whose library paths link; `openFile` shows one (library-relative) in the Library. */
    library?: string;
    openFile?: (path: string) => void;
    repos?: Readonly<Record<string, string>>;
    focus?: Thread;
    openThread: (id: string) => void;
    threadHref?: (id: string) => string;
}): ReferenceHost {
    const links = useMemo(() => threads.flatMap((th) => th.links ?? []), [threads]);
    const focusRepo = focus && (repos?.[focus.repo_path ?? ''] ?? soleRepo(focus.links ?? []));
    const shape = JSON.stringify([
        threads.map((th) => [th.id, th.seq, th.title]),
        Object.values(repos ?? {}).sort(),
        focusRepo ?? '',
        library ?? '',
        links.map((l) => [l.repo, l.number, l.kind, l.url]),
    ]);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `shape` is what the index is built from
    const index = useMemo(() => buildIndex({ threads, repos: Object.values(repos ?? {}), focusRepo, links, library }), [shape]);
    const open = useRef(openThread);
    open.current = openThread;
    const href = useRef(threadHref);
    href.current = threadHref;
    const file = useRef(openFile);
    file.current = openFile;
    const canOpenFile = !!openFile;
    return useMemo<ReferenceHost>(() => {
        const byId = new Map(threads.map((th) => [th.id, th]));
        return {
            index,
            openThread: (id) => open.current(id),
            threadHref: (id) => href.current?.(id) ?? '#',
            openFile: canOpenFile ? (path) => file.current?.(path) : undefined,
            threadCard: (id) => {
                const th = byId.get(id);
                return th ? <ThreadCard thread={th} /> : null;
            },
            linkCard: (repo, number) => {
                const link = links.find((l) => l.number === number && l.repo.toLowerCase() === repo.toLowerCase());
                return link ? <LinkCard link={link} /> : null;
            },
        };
    }, [index, threads, links, canOpenFile]);
}

const soleRepo = (links: readonly ThreadLink[]) => {
    const repos = new Set(links.map((l) => l.repo));
    return repos.size === 1 ? links[0].repo : undefined;
};

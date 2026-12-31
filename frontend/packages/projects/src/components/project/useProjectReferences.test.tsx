import { cleanup, fireEvent, render, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../client';
import MarkdownView from '@tingly/transcript/MarkdownView';
import { ReferenceProvider } from '@tingly/transcript/ReferenceLink';
import { useProjectReferences } from './useProjectReferences';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
afterEach(cleanup);

const thread = (over: Partial<Thread>): Thread => ({ id: 't1', seq: 1, title: 'One', status: 'working', ...over }) as Thread;
const pr = { kind: 'pr', repo: 'acme/docs', number: 7, url: 'https://github.com/acme/docs/pull/7', title: 'Docs fix', state: 'open', role: 'opened', created_at: '', refreshed_at: '', attempted_at: '' };

describe('useProjectReferences', () => {
    const threads = [thread({ id: 'a', seq: 1, title: 'App work', repo_path: '/w/app' }), thread({ id: 'd', seq: 2, title: 'Docs work', repo_path: '/w/docs', links: [pr] })];
    const repos = { '/w/app': 'acme/app', '/w/docs': 'acme/docs' };

    it('reads "PR #N" in the open thread\'s repository, and only qualified ones in the conversation', () => {
        const conversation = renderHook(() => useProjectReferences({ threads, repos, openThread: vi.fn() })).result.current;
        const docs = renderHook(() => useProjectReferences({ threads, repos, focus: threads[1], openThread: vi.fn() })).result.current;
        expect(conversation.index.repo).toBeUndefined();
        expect(docs.index.repo).toBe('acme/docs');
    });

    it('keeps its index while only a status changes', () => {
        const { result, rerender } = renderHook(({ list }) => useProjectReferences({ threads: list, repos, openThread: vi.fn() }), { initialProps: { list: threads } });
        const first = result.current.index;
        rerender({ list: threads.map((th) => ({ ...th, status: 'ready' })) });
        expect(result.current.index).toBe(first);
        rerender({ list: [...threads, thread({ id: 'n', seq: 3, title: 'New' })] });
        expect(result.current.index).not.toBe(first);
    });

    it('shows a thread\'s title and status, and a recorded PR\'s, on hover', async () => {
        const Page = () => {
            const host = useProjectReferences({ threads, repos, openThread: vi.fn() });
            return <ReferenceProvider value={host}><MarkdownView content="thread #2 and acme/docs#7" /></ReferenceProvider>;
        };
        const { container, findByText } = render(<Page />);
        const [threadLink, prLink] = container.querySelectorAll('a');
        fireEvent.mouseOver(threadLink);
        expect(await findByText('#2 Docs work')).toBeInTheDocument();
        expect(await findByText('overview.group.working')).toBeInTheDocument();
        fireEvent.mouseOver(prLink);
        expect(await findByText('acme/docs#7 Docs fix')).toBeInTheDocument();
    });
});

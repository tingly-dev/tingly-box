import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type ThreadEvent } from '../../client';
import type { CitedReader, TranscriptEntry } from '../../transcript';

// A cited message never changes, so each is read once per page life: by the
// thread it was read through and the id as cited.
const cache = new Map<string, Promise<ThreadEvent | null>>();

const key = (threadId: string, id: string) => `${threadId}\u0000${id}`;

const readCited = (threadId: string, ids: string[]): Promise<(ThreadEvent | null)[]> => {
    const missing = ids.filter((id) => !cache.has(key(threadId, id)));
    if (missing.length > 0) {
        const read = unwrap(api.GET('/api/v1/threads/{id}/cited', { params: { path: { id: threadId }, query: { ids: missing.join(',') } } }))
            .then((r) => r.messages ?? []);
        for (const id of missing) {
            const bare = id.trim().replace(/^\[|\]$/g, '').replace(/^m:/, '').trim();
            const one = read.then((found) => found.find((e) => !!bare && e.id.startsWith(bare)) ?? null);
            // A failed read is tried again next time.
            one.catch(() => cache.delete(key(threadId, id)));
            cache.set(key(threadId, id), one);
        }
    }
    return Promise.all(ids.map((id) => cache.get(key(threadId, id))!));
};

// useCitedReader reads, through a thread of a project (its conversation or
// any of its threads), the user's messages a coordinator cited, as transcript
// entries: the text, its time, and where it was sent from.
export function useCitedReader(threadId: string | undefined): CitedReader | undefined {
    const { t } = useTranslation('projects');
    return useMemo(() => {
        if (!threadId) return undefined;
        const entry = (e: ThreadEvent): TranscriptEntry => ({
            id: e.id,
            role: 'user',
            content: e.content,
            timestamp: e.created_at,
            ...(e.source === 'im'
                ? { imSource: { platform: e.source_platform ?? '', chatId: e.source_chat_id ?? '' } }
                : { author: e.source === 'schedule' ? t('conversation.citedSchedule') : t('conversation.citedWeb') }),
        });
        return async (ids) => (await readCited(threadId, ids)).filter((e): e is ThreadEvent => !!e).map(entry);
    }, [threadId, t]);
}

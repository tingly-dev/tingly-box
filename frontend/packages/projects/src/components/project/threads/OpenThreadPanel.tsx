import { useLayoutEffect, type ReactNode, type RefObject } from 'react';
import type { ThreadEvent } from '../../../client';
import { useTranscript } from '../../../hooks/useTranscript';
import { ThreadPanel, type ThreadPanelProps } from './ThreadPanel';

/**
 * How the page hands the open thread's live entries to its panel: the panel
 * holds the transcript, so a streamed event renders the panel, not the page
 * around it.
 */
export interface OpenThreadFeed {
    threadId: string;
    /** A live entry of the open thread, from the project's event stream. */
    apply: (e: ThreadEvent) => void;
    /** Reads what was missed (the stream reconnected). */
    catchUp: () => Promise<void>;
}

type Props = Omit<ThreadPanelProps, 'events' | 'more' | 'loading' | 'onLoadEarlier' | 'subagents' | 'running' | 'quotaRing'> & {
    /** Set while the panel is mounted; the page's stream handler calls it. */
    feed: RefObject<OpenThreadFeed | null>;
    /** The composer's quota ring, drawn from the loaded events. */
    quotaRing?: (events: ThreadEvent[]) => ReactNode;
};

/** A turn is in flight while the thread works or waits on a request it raised (approvals only exist inside a running turn). */
export function threadRunning(thread: ThreadPanelProps['thread'], events: ThreadEvent[] | null): boolean {
    return thread?.status === 'working'
        || (thread?.status === 'waiting' && !!events?.some((e) => (e.kind === 'approval' || e.kind === 'ask') && e.payload?.includes('"state":"pending"')));
}

/** The open thread's panel with its transcript: the latest entries, then only what changes (useTranscript). */
export function OpenThreadPanel({ feed, quotaRing, ...props }: Props) {
    const opened = useTranscript(props.threadId);
    const { apply, catchUp } = opened;
    const { threadId } = props;
    useLayoutEffect(() => {
        const mine: OpenThreadFeed = { threadId, apply, catchUp };
        feed.current = mine;
        return () => {
            if (feed.current === mine) feed.current = null;
        };
    }, [feed, threadId, apply, catchUp]);
    const events = opened.events;
    return (
        <ThreadPanel
            {...props}
            events={events}
            locateMessage={opened.locateMessage}
            more={opened.more}
            loading={opened.loading}
            onLoadEarlier={opened.loadEarlier}
            subagents={opened.subagents}
            running={threadRunning(props.thread, events)}
            quotaRing={events && quotaRing ? quotaRing(events) : undefined}
        />
    );
}

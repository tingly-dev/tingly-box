import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { readLocal, writeLocal } from '../utils/storage';

/** Within this many pixels of the bottom still counts as following the latest entry. */
const NEAR_BOTTOM = 80;
/** How long to wait before writing the recorded position; a scroll fires in bursts. */
const SAVE_DELAY = 150;

/** The recorded scroll state of one conversation. */
interface SavedScroll {
    /** At (or near) the bottom: follow new entries. */
    following: boolean;
    /** The scroll offset to come back to when the view was not following. */
    top: number;
}

const keyOf = (conversationId: string) => `conversation.scroll.${conversationId}`;

function readSaved(conversationId: string): SavedScroll | null {
    const raw = readLocal(keyOf(conversationId));
    if (!raw) return null;
    try {
        const v = JSON.parse(raw) as Partial<SavedScroll>;
        if (typeof v.following === 'boolean' && typeof v.top === 'number' && Number.isFinite(v.top)) {
            return { following: v.following, top: Math.max(0, v.top) };
        }
    } catch {
        // An unreadable value falls back to the default: follow the latest.
    }
    return null;
}

export interface ConversationScrollOptions {
    /** The conversation the recorded position belongs to (its storage key). */
    conversationId: string;
    /** The transcript entries: a new array on every change, streamed text included. */
    messages: readonly unknown[];
    /** A turn is running (its working line changes the height). */
    busy: boolean;
    /** The detail level: detailed renders more, which changes the height. */
    detail: unknown;
}

export interface ConversationScroll {
    /** The scroller: read rows in it, and hand it to "load earlier". */
    scroller: RefObject<HTMLDivElement | null>;
    /** The transcript's content box; watched so following keeps it pinned to the bottom as it grows. */
    contentRef: RefObject<HTMLDivElement | null>;
    /** Reads a scroll: following while at the bottom, a pinned position otherwise. */
    onScroll: () => void;
    /** Away from the bottom: show the "back to latest" control. */
    awayFromBottom: boolean;
    /** Jump to (and keep following) the latest entry. */
    toLatest: (behavior?: ScrollBehavior) => void;
    /** Stop following at the current position, before a deliberate jump elsewhere. */
    pause: () => void;
}

/**
 * A conversation's scroll position, recorded per conversation so it survives a
 * remount (opening the chat, navigating back). The latest entry shows by
 * default; a user who scrolled up keeps the position they moved to, and new
 * entries are only followed while the view is at the bottom. Content that
 * grows after a scroll (an image, a folded card) does not pull a reader back.
 */
export function useConversationScroll({ conversationId, messages, busy, detail }: ConversationScrollOptions): ConversationScroll {
    const scroller = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    // Following the latest entry; restored from storage when a conversation opens.
    const following = useRef(true);
    // The conversation whose recorded position has been applied (once per open).
    const restoredFor = useRef<string | null>(null);
    const [awayFromBottom, setAwayFromBottom] = useState(false);
    // The position, kept so the throttled write has the latest value.
    const top = useRef(0);
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    const pending = useRef<{ key: string; value: SavedScroll } | null>(null);

    const flush = useCallback(() => {
        if (timer.current !== undefined) {
            clearTimeout(timer.current);
            timer.current = undefined;
        }
        if (pending.current) {
            writeLocal(pending.current.key, JSON.stringify(pending.current.value));
            pending.current = null;
        }
    }, []);

    const save = useCallback((value: SavedScroll) => {
        pending.current = { key: keyOf(conversationId), value };
        if (timer.current === undefined) timer.current = setTimeout(flush, SAVE_DELAY);
    }, [conversationId, flush]);

    const pinToBottom = useCallback(() => {
        const el = scroller.current;
        if (!el) return;
        el.scrollTop = el.scrollHeight;
        top.current = el.scrollTop;
    }, []);

    // Apply the recorded position once per conversation, then keep the latest
    // entry in view whenever the transcript changes and we are following it.
    useLayoutEffect(() => {
        const el = scroller.current;
        if (!el) return;
        if (restoredFor.current !== conversationId) {
            restoredFor.current = conversationId;
            const saved = readSaved(conversationId);
            if (saved && !saved.following) {
                el.scrollTop = saved.top;
                // The saved offset may no longer be away from the bottom (a
                // shorter transcript, or the content was trimmed): follow then.
                const near = el.scrollHeight - el.scrollTop - el.clientHeight < NEAR_BOTTOM;
                following.current = near;
                top.current = el.scrollTop;
                setAwayFromBottom(!near);
            } else {
                following.current = true;
                pinToBottom();
                setAwayFromBottom(false);
            }
            return;
        }
        if (following.current) pinToBottom();
    }, [conversationId, messages, busy, detail, pinToBottom]);

    // Content that grows after that effect (an image finishing, a card folding
    // open) must not leave a follower short of the bottom, and must not move a
    // reader who scrolled up.
    useEffect(() => {
        const el = scroller.current;
        const content = contentRef.current;
        if (!el || !content || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(() => {
            if (following.current) {
                el.scrollTop = el.scrollHeight;
                top.current = el.scrollTop;
            }
        });
        ro.observe(content);
        return () => ro.disconnect();
    }, [conversationId]);

    // Write the last position when the conversation is left (a throttled write
    // may still be pending).
    useEffect(() => flush, [conversationId, flush]);

    const onScroll = useCallback(() => {
        const el = scroller.current;
        if (!el) return;
        const near = el.scrollHeight - el.scrollTop - el.clientHeight < NEAR_BOTTOM;
        following.current = near;
        top.current = el.scrollTop;
        setAwayFromBottom(!near);
        save({ following: near, top: el.scrollTop });
    }, [save]);

    const toLatest = useCallback((behavior: ScrollBehavior = 'auto') => {
        const el = scroller.current;
        following.current = true;
        setAwayFromBottom(false);
        if (el) {
            if (behavior === 'smooth') el.scrollTo({ top: el.scrollHeight, behavior });
            else el.scrollTop = el.scrollHeight;
            top.current = el.scrollTop;
        }
        save({ following: true, top: top.current });
    }, [save]);

    const pause = useCallback(() => {
        following.current = false;
        const el = scroller.current;
        if (el) top.current = el.scrollTop;
        setAwayFromBottom(true);
        save({ following: false, top: top.current });
    }, [save]);

    return { scroller, contentRef, onScroll, awayFromBottom, toLatest, pause };
}

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { updateImageProfile } from '../imageProfileStore';
import { newPromptId, type ImageProfile, type ProfilePrompt } from '../imageProfileTypes';
import { usePromptStore } from './usePromptStore';

// The prompts with `text` folded into prompt `id`; the same array back when nothing changed.
const withText = (prompts: ProfilePrompt[], id: string, text: string) => (
    prompts.some((item) => item.id === id && item.text !== text)
        ? prompts.map((item) => (item.id === id ? { ...item, text } : item))
        : prompts
);

// Pause after the last keystroke before the prompt is saved into the profile.
const PROMPT_SAVE_DELAY_MS = 600;

export function usePromptGroups(profile?: ImageProfile, handedPrompt?: string) {
    const profileId = profile?.id;
    // The blank workbench also supports groups before its first submission.
    const [profilePrompts, setProfilePrompts] = useState<ProfilePrompt[]>(profile?.prompts ?? [{ id: 'p1', name: '', text: '' }]);
    const [activePromptId, setActivePromptId] = useState(profile?.activePromptId ?? 'p1');
    const promptStore = usePromptStore(
        profile?.prompts.find((item) => item.id === profile.activePromptId)?.text ?? handedPrompt ?? '',
    );
    // The field edits the active saved prompt in place. Typing must stay cheap:
    // keystrokes only touch the prompt store; the text is copied into the saved
    // list (which re-renders the tabs and rewrites the profile store) after a
    // pause, and right away when switching tabs or leaving the page.
    const latest = useRef({ prompts: profilePrompts, activePromptId });
    useLayoutEffect(() => {
        latest.current = { prompts: profilePrompts, activePromptId };
    }, [profilePrompts, activePromptId]);
    // The saved list with the field's current text folded into the active prompt.
    const syncedPrompts = useCallback(
        () => withText(latest.current.prompts, latest.current.activePromptId, promptStore.get()),
        [promptStore],
    );
    // Tab actions load another prompt's text into the field. That is not an
    // edit: it must not schedule a save under the id that is still active (the
    // state update has not rendered yet), which would write the new tab's text
    // over the old tab's.
    const saveTimer = useRef<number | undefined>(undefined);
    const loadingPrompt = useRef(false);
    const loadPrompt = useCallback((text: string) => {
        window.clearTimeout(saveTimer.current);
        loadingPrompt.current = true;
        try { promptStore.set(text); } finally { loadingPrompt.current = false; }
    }, [promptStore]);
    useEffect(() => {
        if (!profileId) return;
        const unsubscribe = promptStore.subscribe(() => {
            if (loadingPrompt.current) return;
            // The id the text was typed under, not whichever is active when the timer fires.
            const id = latest.current.activePromptId;
            window.clearTimeout(saveTimer.current);
            saveTimer.current = window.setTimeout(() => {
                setProfilePrompts((current) => withText(current, id, promptStore.get()));
            }, PROMPT_SAVE_DELAY_MS);
        });
        return () => {
            unsubscribe();
            window.clearTimeout(saveTimer.current);
        };
    }, [profileId, promptStore]);
    // Leaving inside the delay — a route change or a reload — must not lose the last words.
    useEffect(() => {
        if (!profileId) return;
        const flush = () => {
            const next = syncedPrompts();
            if (next !== latest.current.prompts) updateImageProfile(profileId, { prompts: next });
        };
        window.addEventListener('pagehide', flush);
        return () => {
            window.removeEventListener('pagehide', flush);
            flush();
        };
    }, [profileId, syncedPrompts]);

    // Stable identities (they read through `latest`), so the memoised tab row
    // is not re-rendered by every keystroke in the prompt field.
    const tabActions = useMemo(() => ({
        select: (id: string) => {
            const { activePromptId: current } = latest.current;
            if (id === current) return;
            const synced = syncedPrompts();
            setProfilePrompts(synced);
            setActivePromptId(id);
            loadPrompt(synced.find((item) => item.id === id)?.text ?? '');
        },
        add: (text = '') => {
            const id = newPromptId();
            // Read before the field is cleared below.
            const synced = syncedPrompts();
            setProfilePrompts([...synced, { id, name: '', text }]);
            setActivePromptId(id);
            loadPrompt(text);
        },
        remove: (id: string) => {
            const { prompts, activePromptId: current } = latest.current;
            const index = prompts.findIndex((item) => item.id === id);
            if (index === -1 || prompts.length < 2) return;
            const remaining = syncedPrompts().filter((item) => item.id !== id);
            setProfilePrompts(remaining);
            if (id === current) {
                // The neighbour takes its place, as closing a tab would.
                const next = remaining[Math.min(index, remaining.length - 1)];
                setActivePromptId(next.id);
                loadPrompt(next.text);
            }
        },
        rename: (id: string, name: string) => setProfilePrompts((current) => current.map((item) => (item.id === id ? { ...item, name } : item))),
    }), [loadPrompt, syncedPrompts]);

    return { profilePrompts, activePromptId, promptStore, syncedPrompts, tabActions };
}

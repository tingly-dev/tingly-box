import { forwardRef, useImperativeHandle, useState } from 'react';
import type { Attachment } from '../client';
import { Composer, type ComposerProps } from './Composer';
import { historyStorageKey, readLocal, removeLocal, writeLocal } from '../utils/storage';

type Props = Omit<ComposerProps, 'text' | 'onTextChange' | 'onAccepted' | 'keepUntilSent' | 'sendWhileStreaming' | 'historyKey'> & {
    /** Names the draft: what is typed but not sent survives leaving the page or a reload. It also names the conversation's stored input history. */
    draftKey: string;
};

export interface ThreadComposerHandle {
    /** Puts text back in the box after what is typed, e.g. messages that were held and then dropped. */
    addToDraft: (text: string) => void;
    /** Adds files that are already stored (sent before) to the message being written. */
    addAttachments: (items: Attachment[]) => void;
}

/**
 * The message box of a conversation with an agent, a project's own or a
 * thread's: the same draft, the same "send while a turn runs" and the same
 * rules for when the text leaves the box, so every surface behaves alike.
 * Mount it with a key per conversation so its draft starts fresh.
 */
export const ThreadComposer = forwardRef<ThreadComposerHandle, Props>(function ThreadComposer({ draftKey, ...rest }, ref) {
    const key = `draft.${draftKey}`;
    const [draft, setDraftState] = useState(() => readLocal(key) ?? '');
    const [attachSeed, setAttachSeed] = useState<Attachment[] | undefined>(undefined);
    const setDraft = (text: string) => {
        setDraftState(text);
        if (text) writeLocal(key, text);
        else removeLocal(key);
    };
    useImperativeHandle(ref, () => ({
        addToDraft: (text) => setDraft(draft.trim() === '' ? text : `${draft}\n\n${text}`),
        addAttachments: (items) => setAttachSeed([...items]),
    }));
    return (
        <Composer
            {...rest}
            keepUntilSent
            sendWhileStreaming
            slashCommands
            historyKey={historyStorageKey(draftKey)}
            attachSeed={attachSeed}
            text={draft}
            onTextChange={setDraft}
            // Clear only what was sent: typing may have gone on meanwhile.
            onAccepted={(sent) => setDraftState((prev) => {
                if (prev !== sent) return prev;
                removeLocal(key);
                return '';
            })}
        />
    );
});

// What the bot page needs to know about where its chats are bound. The
// Workspace (Projects) owns bindings; while it is on, BotChatsLayer supplies
// this from Projects' own data, and with it off the bot page has none (no
// binding column, and a chat's route ends at access).
import type { BindingFact } from './chatRoute';

export interface BoundTo extends BindingFact {
    /** Where the project (or folder) opens. */
    href: string;
    /** Which of its threads the chat talks to, when that is worth saying. */
    detail?: string;
}

export interface BotChatBindings {
    /** The bindings have been read; before that every chat reads as unknown, not unbound. */
    loaded: boolean;
    /** The chat's binding, or null when it has none. */
    of: (platform: string, chatId: string) => BoundTo | null;
    /** Opens the bind dialog (bind, move or unbind) for the chat. */
    bind: (chat: BindableChat) => void;
}

export interface BindableChat {
    platform: string;
    chatId: string;
    kind: 'direct' | 'group';
    alias?: string;
    /** `平台 · alias · id`, for the dialog's title and toasts. */
    title: string;
}

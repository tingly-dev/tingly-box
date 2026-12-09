// Where a bot card's chats come from. Empty unless the Workspace is on; then
// BotChatsLayer (lazy, so @tingly/projects stays out of the bot page's chunk)
// fills it with Projects' chats-and-bindings table for each bot.
import { createContext, useContext, type ReactNode } from 'react';
import type { BotSettings } from '@/types/bot';

export interface BotChatsSlot {
    /** The chats of one bot, with where each is bound and a bind action. */
    render: (botUuid: string) => ReactNode;
    /** List the chats again (access changed, a bot was added or removed). */
    reload: () => void;
    /** PROTOTYPE (mock only): the access-folded table with its side panel. */
    renderProto?: (bot: BotSettings, actions: BotProtoActions) => ReactNode;
}

export interface BotProtoActions {
    onEnableBot: () => void;
    onEnableRemote: () => void;
    onEdit: () => void;
    manageOpen: boolean;
    onManageClose: () => void;
    onToggleRemote: (on: boolean) => void;
    onProfile: () => void;
    profileName: string;
}

export const BotChatsSlotContext = createContext<BotChatsSlot | null>(null);

export const useBotChatsSlot = () => useContext(BotChatsSlotContext);

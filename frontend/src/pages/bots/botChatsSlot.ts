// Where a bot card's chat bindings come from. Empty unless the Workspace is
// on; then BotChatsLayer (lazy, so @tingly/projects stays out of the bot
// page's chunk) fills it from Projects' bindings and project directory.
import { createContext, useContext } from 'react';
import type { BotChatBindings } from '@/components/bot/chatBindings';

export interface BotChatsSlot {
    /** One bot's view of the bindings: where each of its chats is bound, and the bind dialog. */
    bindingsFor: (botUuid: string) => BotChatBindings;
    /** Read the chats and bindings again (a bot was added, removed or switched). */
    reload: () => void;
}

export const BotChatsSlotContext = createContext<BotChatsSlot | null>(null);

export const useBotChatsSlot = () => useContext(BotChatsSlotContext);

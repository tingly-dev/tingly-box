// Projects' bindings under the bot page's chat tables (see botChatsSlot).
// Lazy-loaded by BotOverviewPage only while the Workspace is on.
import { useMemo, type ReactNode } from 'react';
import { BotChatsProvider, ProjectsHostProvider, chatKey, imDestination, useBotChats } from '@tingly/projects';
import { projectsHost } from '@/pages/projects/projectsHost';
import type { BotChatBindings } from '@/components/bot/chatBindings';
import { BotChatsSlotContext, type BotChatsSlot } from './botChatsSlot';

function Slot({ children }: { children: ReactNode }) {
    const { bindings, byChat, directory, move, reload } = useBotChats();
    const value = useMemo<BotChatsSlot>(() => ({
        bindingsFor: (botUuid): BotChatBindings => ({
            loaded: bindings !== null,
            of: (platform, chatId) => {
                const b = byChat.get(chatKey(platform, chatId));
                if (!b?.project_id) return null;
                const place = directory.get(b.project_id);
                return { projectId: b.project_id, name: place?.name, paused: Boolean(place?.paused), href: imDestination(b, place, projectsHost.paths) };
            },
            bind: (chat) => move({ ...chat, botUuid, state: 'ok' }),
        }),
        reload,
    }), [bindings, byChat, directory, move, reload]);
    return <BotChatsSlotContext.Provider value={value}>{children}</BotChatsSlotContext.Provider>;
}

const BotChatsLayer = ({ children }: { children: ReactNode }) => (
    <ProjectsHostProvider host={projectsHost}>
        <BotChatsProvider>
            <Slot>{children}</Slot>
        </BotChatsProvider>
    </ProjectsHostProvider>
);

export default BotChatsLayer;

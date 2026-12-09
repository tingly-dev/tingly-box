// Projects' chats and bindings under the bot page's cards (see botChatsSlot).
// Lazy-loaded by BotOverviewPage only while the Workspace is on.
import { useMemo, type ReactNode } from 'react';
import { BotChats, BotChatsProvider, ProjectsHostProvider, useBotChats } from '@tingly/projects';
import { projectsHost } from '@/pages/projects/projectsHost';
import { BotChatsSlotContext, type BotChatsSlot } from './botChatsSlot';
import BotAccessTableProto from './proto/BotAccessTableProto';
import { protoEnabled } from './proto/protoSwitch';

function Slot({ children }: { children: ReactNode }) {
    const { reload } = useBotChats();
    const value = useMemo<BotChatsSlot>(() => ({
        render: (uuid) => <BotChats botUuid={uuid} />,
        reload,
        renderProto: protoEnabled ? (bot, variant, actions) => <BotAccessTableProto bot={bot} variant={variant} {...actions} /> : undefined,
    }), [reload]);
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

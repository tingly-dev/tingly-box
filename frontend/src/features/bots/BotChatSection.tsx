// One bot card's chats: the bot's access (read once, here) and its table.
import type { BotSettings } from '@/types/bot';
import BotChatTable, { type BotChatTableProps } from './BotChatTable';
import { useRemoteAccess } from './useRemoteAccess';

export default function BotChatSection(props: Omit<BotChatTableProps, 'access'> & { bot: BotSettings }) {
    const access = useRemoteAccess(props.bot.uuid);
    return <BotChatTable {...props} access={access} />;
}

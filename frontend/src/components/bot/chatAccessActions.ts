// The writes behind a chat's access on the bot page: one function per change,
// each re-reading the bot's chats afterwards so the table, the status line
// and the management dialog read one copy (useRemoteAccess).
import { useCallback, useState } from 'react';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { chatPermissionAllowed } from '@/types/bot';
import type { BotGroupDetail, DirectChatDetail, GroupActor } from '@/types/bot';
import type { ChatSubject } from './chatRoute';

export const PRIVILEGED = 'remote_control.privileged';

// Remote rows are always written as one batch: a partial failure must never
// leave start=allow with approve=deny, which silently breaks permission
// replies. "Any folder and files" is kept when control is given back, taken
// with it when control goes, and never turned on as a side effect.
export const remoteRows = (allow: boolean, keepPrivileged: boolean) => {
    const effect = allow ? 'allow' as const : 'deny' as const;
    return [
        { capability: 'remote_control', action: 'access', effect },
        { capability: 'remote_control', action: 'remote_control.start', effect },
        { capability: 'remote_control', action: 'remote_control.approve', effect },
        { capability: 'remote_control', action: PRIVILEGED, effect: allow && keepPrivileged ? 'allow' as const : 'deny' as const },
    ];
};

const allow = (on: boolean) => (on ? 'allow' as const : 'deny' as const);

export function useChatAccessActions(botUuid: string, reload: () => Promise<void>) {
    const notify = useNotify();
    const [busy, setBusy] = useState(false);

    const run = useCallback(async (write: () => Promise<unknown>) => {
        setBusy(true);
        try {
            await write();
        } catch (e) {
            notify.error((e as Error).message);
        } finally {
            await reload();
            setBusy(false);
        }
    }, [notify, reload]);

    const writeAlias = (subject: ChatSubject, alias: string) => subject.kind === 'direct'
        ? api.setBotDirectChatAlias(botUuid, subject.chat.chat.id, alias)
        : api.setBotGroupAlias(botUuid, subject.group.group.id, alias);

    return {
        busy,
        /** Can control / not allowed / blocked. Rows first, unblock second: a failed write leaves a blocked chat blocked. */
        setDirect: (chat: DirectChatDetail, level: 'control' | 'none' | 'blocked') => run(async () => {
            if (level === 'blocked') {
                await api.setBotDirectChatBlocked(botUuid, chat.chat.id, true);
                return;
            }
            await api.setBotDirectChatPermissions(botUuid, chat.chat.id, remoteRows(level === 'control', chatPermissionAllowed(chat, 'remote_control', PRIVILEGED)));
            if (chat.chat.blocked) await api.setBotDirectChatBlocked(botUuid, chat.chat.id, false);
        }),
        setPrivileged: (chat: DirectChatDetail, on: boolean) =>
            run(() => api.setBotDirectChatPermission(botUuid, chat.chat.id, 'remote_control', PRIVILEGED, allow(on))),
        setGroupRemote: (group: BotGroupDetail, on: boolean) => run(async () => {
            await api.setBotGroupCapability(botUuid, group.group.id, 'remote_control', allow(on));
            if (on && group.group.blocked) await api.setBotGroupBlocked(botUuid, group.group.id, false);
        }),
        unblockGroup: (group: BotGroupDetail) => run(() => api.setBotGroupBlocked(botUuid, group.group.id, false)),
        addMember: (group: BotGroupDetail, externalId: string, name?: string) =>
            run(() => api.addBotGroupActor(botUuid, group.group.id, externalId, externalId, name || undefined)),
        /** There is no delete for a group actor: taking start and approve away is what removes them from the people who can drive the bot. */
        removeMember: (group: BotGroupDetail, actor: GroupActor) => run(async () => {
            for (const action of ['remote_control.start', 'remote_control.approve', PRIVILEGED]) {
                await api.setBotGroupActorPermission(botUuid, group.group.id, actor.actor.id, 'remote_control', action, 'deny');
            }
        }),
        setMemberPrivileged: (group: BotGroupDetail, actor: GroupActor, on: boolean) =>
            run(() => api.setBotGroupActorPermission(botUuid, group.group.id, actor.actor.id, 'remote_control', PRIVILEGED, allow(on))),
        rename: (subject: ChatSubject, alias: string) => run(() => writeAlias(subject, alias)),
        // Unlike a fire-and-forget dialog action the inline editor needs the
        // rejection, so it can keep its draft and show the error at the field.
        renameInline: async (subject: ChatSubject, alias: string) => {
            await writeAlias(subject, alias);
            await reload();
        },
    };
}

export type ChatAccessActions = ReturnType<typeof useChatAccessActions>;

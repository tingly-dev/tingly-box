// The words for a chat's route on the bot page: what the chat sees at each
// closed gate (the table's status line), the gate's name and why (the
// management dialog), and the action that opens it.
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { RouteFix, RouteReason } from './chatRoute';

export function useChatRouteText() {
    const { t } = useTranslation();
    return useMemo(() => {
        // What happens to a message, in the chat's terms: the table's status.
        const outcome: Record<RouteReason, string> = {
            botOff: t('botChats.outcome.botOff', { defaultValue: 'Not received: bot is off' }),
            botPaused: t('botChats.outcome.botPaused', { defaultValue: 'Not received: bot is paused' }),
            remoteOff: t('botChats.outcome.remoteOff', { defaultValue: 'Not taken in: Remote Control is off' }),
            blocked: t('botChats.outcome.blocked', { defaultValue: 'Dropped' }),
            unpaired: t('botChats.outcome.unpaired', { defaultValue: 'Only gets the pairing hint' }),
            notAllowed: t('botChats.outcome.notAllowed', { defaultValue: 'Refused: not allowed' }),
            groupOff: t('botChats.outcome.groupOff', { defaultValue: 'Ignored' }),
            groupNobody: t('botChats.outcome.groupNobody', { defaultValue: 'Ignored silently' }),
            unbound: t('botChats.outcome.unbound', { defaultValue: 'Asked to bind first' }),
            projectPaused: t('botChats.outcome.projectPaused', { defaultValue: 'Fails: project paused' }),
        };
        // The closed gate and why, for the management dialog.
        const why: Record<RouteReason, string> = {
            botOff: t('botChats.why.botOff', { defaultValue: 'The bot is off, so it receives nothing.' }),
            botPaused: t('botChats.why.botPaused', { defaultValue: 'The bot is paused (its platform session expired); nothing arrives until you sign in again.' }),
            remoteOff: t('botChats.why.remoteOff', { defaultValue: 'Remote Control is off for this bot, so it takes no messages in.' }),
            blocked: t('botChats.why.blocked', { defaultValue: 'This chat is blocked: its messages are dropped without a reply.' }),
            unpaired: t('botChats.why.unpaired', { defaultValue: 'Not paired yet: the bot only answers with the pairing hint.' }),
            notAllowed: t('botChats.why.notAllowed', { defaultValue: 'This chat may not control the bot: it answers "not allowed".' }),
            groupOff: t('botChats.why.groupOff', { defaultValue: 'Remote Control is off in this group: the bot ignores it.' }),
            groupNobody: t('botChats.why.groupNobody', { defaultValue: 'Nobody in this group may control the bot yet: messages are ignored silently, and a command gets its sender their own ID to add.' }),
            unbound: t('botChats.why.unbound', { defaultValue: 'Not bound to a project: the bot asks to pick one with /bind first.' }),
            projectPaused: t('botChats.why.projectPaused', { defaultValue: 'The project is paused: delivery fails and the bot tells the chat why.' }),
        };
        const fix: Record<RouteFix, string> = {
            enableBot: t('botChats.fix.enableBot', { defaultValue: 'Turn on' }),
            signIn: t('botChats.fix.signIn', { defaultValue: 'Sign in again' }),
            enableRemote: t('botChats.fix.enableRemote', { defaultValue: 'Turn on Remote' }),
            unblock: t('botChats.fix.unblock', { defaultValue: 'Unblock' }),
            pair: t('botChats.fix.pair', { defaultValue: 'Pair' }),
            allow: t('botChats.fix.allow', { defaultValue: 'Allow' }),
            groupOn: t('botChats.fix.groupOn', { defaultValue: 'Turn on here' }),
            addPeople: t('botChats.fix.addPeople', { defaultValue: 'Add people' }),
            bind: t('botChats.fix.bind', { defaultValue: 'Bind' }),
            openProject: t('botChats.fix.openProject', { defaultValue: 'Open project' }),
        };
        return {
            outcome: (reason?: RouteReason, withProject = true) => reason ? outcome[reason]
                : withProject ? t('botChats.outcome.reached', { defaultValue: 'Reaches the project' }) : t('botChats.outcome.reachedAgent', { defaultValue: 'Reaches Claude Code' }),
            why: (reason: RouteReason) => why[reason],
            fix: (f: RouteFix) => fix[f],
        };
    }, [t]);
}

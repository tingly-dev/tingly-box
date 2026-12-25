// chatRoute: the gates one chat's message passes on its way to a project, in
// order, read from the state the bot page already has (the bot's settings and
// runtime, the chat's access rows, its binding). The first closed gate is the
// chat's status on the bot page and the highlighted node in its management
// dialog; each closed gate names the one action that opens it.
// Mirrors remote/chat (handleInboundGate, AuthorizationGate, routeToProject);
// see .design/bots-access-table.md.
import type { BotGroupDetail, BotSettings, DirectChatDetail, GroupActor } from '@/types/bot';
import { actorAllowed, capabilityEnabled, chatCanControl, isPairingRequired } from '@/types/bot';

export type RouteStepId = 'bot' | 'remote' | 'access' | 'bind' | 'project';
export type RouteReason =
    | 'botOff' | 'botPaused' | 'remoteOff'
    | 'blocked' | 'unpaired' | 'notAllowed' | 'groupOff' | 'groupNobody'
    | 'unbound' | 'projectPaused';
export type RouteFix =
    | 'enableBot' | 'signIn' | 'enableRemote'
    | 'unblock' | 'pair' | 'allow' | 'groupOn' | 'addPeople'
    | 'bind' | 'openProject';

export interface RouteStep {
    id: RouteStepId;
    ok: boolean;
    reason?: RouteReason;
    fix?: RouteFix;
}

export type ChatSubject =
    | { kind: 'direct'; chat: DirectChatDetail }
    | { kind: 'group'; group: BotGroupDetail };

/** Where a chat is bound, as far as the bot page needs to know. */
export interface BindingFact {
    projectId: string;
    name?: string;
    paused?: boolean;
}

export type DirectLevel = 'control' | 'none' | 'blocked' | 'unpaired';

export interface ChatRoute {
    steps: RouteStep[];
    /** The first closed gate; none when the message reaches its project. */
    blocker?: RouteStep;
    /** The blocker is the bot's, so it stops every chat of the bot. */
    botWide: boolean;
}

const FIX: Record<RouteReason, RouteFix> = {
    botOff: 'enableBot', botPaused: 'signIn', remoteOff: 'enableRemote',
    blocked: 'unblock', unpaired: 'pair', notAllowed: 'allow', groupOff: 'groupOn', groupNobody: 'addPeople',
    unbound: 'bind', projectPaused: 'openProject',
};

const step = (id: RouteStepId, reason?: RouteReason): RouteStep =>
    reason ? { id, ok: false, reason, fix: FIX[reason] } : { id, ok: true };

/** A direct chat's standing with the bot. "none" covers half-granted rows too: they cannot drive it either. */
export function directLevel(bot: BotSettings, chat: DirectChatDetail): DirectLevel {
    if (chat.chat.blocked) return 'blocked';
    if (isPairingRequired(bot) && !chat.chat.peer_actor_id) return 'unpaired';
    return chatCanControl(chat) ? 'control' : 'none';
}

/** The people in a group who may drive the bot (start and approve). */
export const groupControllers = (group: BotGroupDetail): GroupActor[] =>
    group.actors.filter((a) => actorAllowed(a, 'remote_control.start') && actorAllowed(a, 'remote_control.approve'));

function accessReason(bot: BotSettings, subject: ChatSubject): RouteReason | undefined {
    if (subject.kind === 'direct') {
        const level = directLevel(bot, subject.chat);
        return level === 'control' ? undefined : level === 'none' ? 'notAllowed' : level;
    }
    const { group } = subject;
    if (group.group.blocked) return 'blocked';
    if (group.capabilities.remote_control !== 'allow') return 'groupOff';
    return groupControllers(group).length === 0 ? 'groupNobody' : undefined;
}

/**
 * @param binding the chat's binding: a fact, null when it has none, undefined
 * when bindings are not part of this page (Workspace off) — the route then
 * ends at access.
 */
export function chatRoute(bot: BotSettings, subject: ChatSubject, binding: BindingFact | null | undefined): ChatRoute {
    const steps: RouteStep[] = [
        step('bot', bot.enabled === false ? 'botOff' : bot.runtime?.paused_until ? 'botPaused' : undefined),
        step('remote', capabilityEnabled(bot, 'remote_control') ? undefined : 'remoteOff'),
        step('access', accessReason(bot, subject)),
    ];
    if (binding !== undefined) {
        steps.push(step('bind', binding ? undefined : 'unbound'));
        if (binding) steps.push(step('project', binding.paused ? 'projectPaused' : undefined));
    }
    const blocker = steps.find((s) => !s.ok);
    return { steps, blocker, botWide: blocker?.id === 'bot' || blocker?.id === 'remote' };
}

/** A stable key for a chat on its bot's page. */
export const subjectKey = (subject: ChatSubject): string =>
    subject.kind === 'direct' ? `direct:${subject.chat.chat.id}` : `group:${subject.group.group.id}`;

/** The platform chat id bindings are keyed by. */
export const subjectChatId = (subject: ChatSubject): string =>
    subject.kind === 'direct' ? subject.chat.chat.external_chat_id : subject.group.group.external_group_id;

export const subjectPlatform = (subject: ChatSubject): string =>
    subject.kind === 'direct' ? subject.chat.chat.platform : subject.group.group.platform;

import { describe, expect, it } from 'vitest';
import type { BotGroupDetail, BotSettings, DirectChatDetail } from '@/types/bot';
import { chatRoute, directLevel } from './chatRoute';

const REMOTE = ['access', 'remote_control.start', 'remote_control.approve'].map((action) => ({ capability: 'remote_control' as const, action, effect: 'allow' as const }));

const bot = (over: Partial<BotSettings> = {}): BotSettings => ({
    uuid: 'b1', platform: 'telegram', enabled: true,
    capabilities: [{ bot_uuid: 'b1', capability: 'remote_control', enabled: true }],
    ...over,
} as BotSettings);

const dm = (over: Partial<DirectChatDetail['chat']> = {}, permissions = REMOTE): DirectChatDetail => ({
    chat: { id: 'c1', bot_uuid: 'b1', platform: 'telegram', external_chat_id: 'telegram:1', peer_actor_id: 'a1', blocked: false, ...over },
    permissions,
});

const group = (remote: 'allow' | 'deny', controllers = 1, blocked = false): BotGroupDetail => ({
    group: { id: 'g1', bot_uuid: 'b1', platform: 'telegram', external_group_id: 'telegram:-1', blocked },
    capabilities: { remote_control: remote },
    actors: Array.from({ length: controllers }, (_, i) => ({
        actor: { id: `a${i}`, external_actor_id: `telegram:${i}` },
        permissions: REMOTE.slice(1),
    })),
});

const bound = { projectId: 'p1', name: 'Docs' };

describe('chatRoute', () => {
    it('reaches the project when every gate is open', () => {
        const r = chatRoute(bot(), { kind: 'direct', chat: dm() }, bound);
        expect(r.blocker).toBeUndefined();
        expect(r.steps.map((s) => s.id)).toEqual(['bot', 'remote', 'access', 'bind', 'project']);
        expect(r.steps.every((s) => s.ok)).toBe(true);
    });

    it('stops at the first closed gate and names its fix', () => {
        const r = chatRoute(bot(), { kind: 'direct', chat: dm({}, []) }, null);
        expect(r.blocker).toMatchObject({ id: 'access', reason: 'notAllowed', fix: 'allow' });
        // the later gate is still read, so two problems show as two
        expect(r.steps.find((s) => s.id === 'bind')).toMatchObject({ ok: false, reason: 'unbound', fix: 'bind' });
    });

    it('a paired chat without Remote rows is not "ok"', () => {
        expect(directLevel(bot(), dm({}, []))).toBe('none');
        expect(directLevel(bot(), dm({ blocked: true }))).toBe('blocked');
    });

    it('an unpaired chat on a pairing bot needs the pairing command', () => {
        const r = chatRoute(bot(), { kind: 'direct', chat: dm({ peer_actor_id: undefined }, []) }, null);
        expect(r.blocker).toMatchObject({ reason: 'unpaired', fix: 'pair' });
    });

    it('a blocked chat is unblocked, not allowed', () => {
        expect(chatRoute(bot(), { kind: 'direct', chat: dm({ blocked: true }) }, bound).blocker).toMatchObject({ reason: 'blocked', fix: 'unblock' });
    });

    it('groups: off, then nobody added, then open', () => {
        expect(chatRoute(bot(), { kind: 'group', group: group('deny') }, bound).blocker).toMatchObject({ reason: 'groupOff', fix: 'groupOn' });
        expect(chatRoute(bot(), { kind: 'group', group: group('allow', 0) }, bound).blocker).toMatchObject({ reason: 'groupNobody', fix: 'addPeople' });
        expect(chatRoute(bot(), { kind: 'group', group: group('allow', 2) }, bound).blocker).toBeUndefined();
        expect(chatRoute(bot(), { kind: 'group', group: group('allow', 2, true) }, bound).blocker).toMatchObject({ reason: 'blocked' });
    });

    it('bot-wide gates come first and are marked as such', () => {
        const off = chatRoute(bot({ enabled: false }), { kind: 'direct', chat: dm() }, bound);
        expect(off.blocker).toMatchObject({ id: 'bot', reason: 'botOff', fix: 'enableBot' });
        expect(off.botWide).toBe(true);
        const paused = chatRoute(bot({ runtime: { running: true, paused_until: 1 } }), { kind: 'direct', chat: dm() }, bound);
        expect(paused.blocker).toMatchObject({ reason: 'botPaused', fix: 'signIn' });
        const remoteOff = chatRoute(bot({ capabilities: [] }), { kind: 'direct', chat: dm() }, bound);
        expect(remoteOff.blocker).toMatchObject({ id: 'remote', reason: 'remoteOff', fix: 'enableRemote' });
        expect(remoteOff.botWide).toBe(true);
    });

    it('a paused project fails delivery', () => {
        expect(chatRoute(bot(), { kind: 'direct', chat: dm() }, { ...bound, paused: true }).blocker)
            .toMatchObject({ id: 'project', reason: 'projectPaused', fix: 'openProject' });
    });

    it('without bindings (Workspace off) the route ends at access', () => {
        const r = chatRoute(bot(), { kind: 'direct', chat: dm() }, undefined);
        expect(r.steps.map((s) => s.id)).toEqual(['bot', 'remote', 'access']);
        expect(r.blocker).toBeUndefined();
    });
});

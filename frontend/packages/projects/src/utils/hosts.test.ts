import { describe, expect, it } from 'vitest';
import { hostOf, isLocal, originOf } from './hosts';

describe('remote ids (D14)', () => {
    it('names the host of a `<host>~<id>` id, and none for this machine\'s', () => {
        expect(hostOf('dev~p1')).toBe('dev');
        expect(hostOf('gpu-rig~0b6f-uuid')).toBe('gpu-rig');
        expect(hostOf('p1')).toBeUndefined();
        expect(hostOf('~p1')).toBeUndefined();
        expect(hostOf('dev~')).toBeUndefined();
        expect(hostOf(undefined)).toBeUndefined();
    });

    it('tells a merged list\'s remote entries by their origin', () => {
        const remote = { id: 'dev~p1', origin: { host_id: 'dev', host_name: 'dev-box', state: 'online' } };
        expect(originOf(remote)?.host_name).toBe('dev-box');
        expect(isLocal(remote)).toBe(false);
        expect(isLocal({ id: 'p1' })).toBe(true);
    });
});

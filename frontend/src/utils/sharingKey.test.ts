import { describe, expect, it } from 'vitest';
import { actionable, keyRef } from './sharingKey';

describe('sharing key refs', () => {
    it('tells keys of different machines apart by their Team', () => {
        expect(keyRef({ team_id: 'T1', key_id: '1' })).not.toBe(keyRef({ team_id: 'dev~T1', key_id: '1' }));
    });

    it("keeps an older host's keys (no key_id) distinct and not actionable", () => {
        const a = { team_id: 'dev~T1', user_id: 'u1' };
        const b = { team_id: 'dev~T1', user_id: 'u2' };
        expect(keyRef(a)).not.toBe(keyRef(b));
        expect(actionable(a)).toBe(false);
        expect(actionable({ key_id: '3' })).toBe(true);
    });
});

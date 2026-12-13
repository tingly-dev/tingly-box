import { describe, expect, it } from 'vitest';
import { identityQuery, teamScopeId, teamScopeValue } from './identityScope';

describe('identity scope', () => {
    it('sends one key as user_id and a whole Team as team_id', () => {
        expect(identityQuery(teamScopeValue('a', 'moved'))).toEqual({ team_id: 'a', user_id: 'moved' });
        expect(identityQuery('all')).toEqual({});
        expect(identityQuery('user-platform')).toEqual({ user_id: 'user-platform' });
        expect(identityQuery(teamScopeValue('team-1'))).toEqual({ team_id: 'team-1' });
    });

    it('round-trips a Team scope value', () => {
        expect(teamScopeId(teamScopeValue('team-1'))).toBe('team-1');
        expect(teamScopeId('user-platform')).toBeNull();
    });
});

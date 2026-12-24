import { describe, expect, it } from 'vitest';
import { CLAUDE_CODE_FIELD_STRUCT } from './ClaudeCodeQuickConfig';

// Its default (off, "0") and the restore of an applied choice are the
// backend's (internal/toolconfig withAutoModeServerDefault, the dialog preview).
describe('CLAUDE_CODE_AUTO_MODE_SERVER', () => {
    it('is a top-level row that switches off to an explicit 0', () => {
        const field = CLAUDE_CODE_FIELD_STRUCT.find(f => f.envName === 'CLAUDE_CODE_AUTO_MODE_SERVER');
        expect(field).toMatchObject({ group: 'behavior', kind: 'bool', offValue: '0' });
        expect(field?.advanced).toBeFalsy();
    });
});

it('places compaction controls first in the configuration field list', () => {
    expect(CLAUDE_CODE_FIELD_STRUCT.slice(0, 2).map(field => field.envName)).toEqual([
        'CLAUDE_CODE_AUTO_COMPACT_WINDOW',
        'CLAUDE_AUTOCOMPACT_PCT_OVERRIDE',
    ]);
});

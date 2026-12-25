import { expect, test } from 'vitest';

import { hasRenamedRule } from './agentSetup';

const rules = [
    { uuid: 'builtin:claude_code:cc', request_model: 'cc', active: true },
    { uuid: 'builtin:claude_code:opus', request_model: 'opus', active: true },
];

test('a rule saved under another name is a rename', () => {
    const next = [rules[0], { ...rules[1], request_model: 'kimi' }];
    expect(hasRenamedRule(rules, next)).toBe(true);
});

test('other edits, and rules the page did not have, are not', () => {
    expect(hasRenamedRule(rules, [{ ...rules[0], active: false }, rules[1]])).toBe(false);
    expect(hasRenamedRule(rules, [...rules, { uuid: 'new', request_model: 'x' }])).toBe(false);
});

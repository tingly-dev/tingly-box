import { describe, expect, it } from 'vitest';
import { composerTokens } from '@tingly/composer';
import { chatLeading } from '@tingly/transcript/chatTokens';

// The transcript and the composer are side-by-side packages, so neither reads
// the other's tokens; the one number they share is checked here.
describe('chat tokens', () => {
    it('reads prose at the composer’s leading', () => {
        expect(chatLeading.reading).toBe(composerTokens.leading);
    });
});

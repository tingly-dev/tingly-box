import { afterEach, describe, expect, it } from 'vitest';
import { armProjectsImHint, disarmProjectsImHint, dismissProjectsImHint, imHintArmed, imHintDismissed } from './imHint';

afterEach(() => {
    window.localStorage.clear();
});

describe('imHint', () => {
    it('arms until shown, and never again once dismissed', () => {
        armProjectsImHint();
        expect(imHintArmed()).toBe(true);
        expect(imHintDismissed()).toBe(false);

        dismissProjectsImHint();
        disarmProjectsImHint();
        expect(imHintArmed()).toBe(false);
        expect(imHintDismissed()).toBe(true);

        // Enabling the power-up again must not arm a dismissed hint.
        armProjectsImHint();
        expect(imHintArmed()).toBe(false);
    });
});

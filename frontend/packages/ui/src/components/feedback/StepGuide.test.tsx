import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { GuideButton, StepGuide, useStepGuide } from './StepGuide';

describe('StepGuide', () => {
    it('numbers the steps and ticks off the done ones', () => {
        render(<StepGuide steps={['Connect', { text: 'Message', done: true }, { text: 'Bind', action: <button>Go</button> }]} />);
        const items = screen.getAllByRole('listitem');
        expect(items.map((li) => li.textContent)).toEqual(['1Connect', 'Message', '3BindGo']);
    });

    it('labels its button by state', () => {
        const { rerender } = render(<GuideButton open={false} onToggle={() => undefined} label="How it works" hideLabel="Hide guide" />);
        expect(screen.getByRole('button', { name: 'How it works' })).toHaveAttribute('aria-expanded', 'false');
        rerender(<GuideButton open onToggle={() => undefined} label="How it works" hideLabel="Hide guide" />);
        fireEvent.click(screen.getByRole('button', { name: 'Hide guide' }));
    });
});

describe('useStepGuide', () => {
    it('is open for a newcomer, folded otherwise until asked, and hidden while loading', () => {
        const { result, rerender } = renderHook(({ fresh }: { fresh: boolean | null }) => useStepGuide(fresh), { initialProps: { fresh: null as boolean | null } });
        expect(result.current).toMatchObject({ shown: false, offer: false });
        rerender({ fresh: true });
        expect(result.current).toMatchObject({ shown: true, offer: false });
        rerender({ fresh: false });
        expect(result.current).toMatchObject({ shown: false, offer: true });
        act(() => result.current.toggle());
        expect(result.current).toMatchObject({ shown: true, asked: true });
    });
});

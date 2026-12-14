import { act, cleanup, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LOADING_PILL_DELAY, LoadingPill, useShowAfter } from './LoadingPill';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); });

describe('useShowAfter', () => {
    it('turns on only after the delay, and off as soon as the read ends', () => {
        const { result, rerender } = renderHook(({ on }) => useShowAfter(on), { initialProps: { on: true } });
        expect(result.current).toBe(false);
        act(() => vi.advanceTimersByTime(LOADING_PILL_DELAY - 1));
        expect(result.current).toBe(false);
        act(() => vi.advanceTimersByTime(1));
        expect(result.current).toBe(true);
        rerender({ on: false });
        expect(result.current).toBe(false);
    });

    it('never shows for a read faster than the delay', () => {
        const { result, rerender } = renderHook(({ on }) => useShowAfter(on), { initialProps: { on: true } });
        act(() => vi.advanceTimersByTime(LOADING_PILL_DELAY / 2));
        rerender({ on: false });
        act(() => vi.advanceTimersByTime(LOADING_PILL_DELAY * 2));
        expect(result.current).toBe(false);
    });
});

describe('LoadingPill', () => {
    it('keeps a polite live region mounted and fills it only while shown', () => {
        const { rerender } = render(<LoadingPill show={false} />);
        const region = screen.getByTestId('loading-region');
        expect(region).toHaveAttribute('aria-live', 'polite');
        expect(region).toBeEmptyDOMElement();
        rerender(<LoadingPill show />);
        expect(screen.getByTestId('loading-region')).toBe(region);
        expect(region).toHaveTextContent('conversation.loading');
    });
});

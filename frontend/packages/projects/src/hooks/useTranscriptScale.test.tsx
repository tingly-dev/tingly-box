import { act, cleanup, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readLocal, writeLocal } from '../utils/storage';
import { readTranscriptScale, stepTranscriptScale, transcriptScaleSx, useTranscriptScale } from './useTranscriptScale';
import { TranscriptFontControl } from '../components/TranscriptFontControl';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

describe('transcript text size', () => {
    it('defaults to 100% and ignores values that are not a step', () => {
        expect(readTranscriptScale()).toBe(1);
        writeLocal('transcript.fontScale', '1.1');
        expect(readTranscriptScale()).toBe(1.1);
        for (const bad of ['3', '0.95', 'big', '']) {
            writeLocal('transcript.fontScale', bad);
            expect(readTranscriptScale()).toBe(1);
        }
    });

    it('steps within the range and stops at both ends', () => {
        expect(stepTranscriptScale(1, 1)).toBe(1.1);
        expect(stepTranscriptScale(1, -1)).toBe(0.9);
        expect(stepTranscriptScale(1.25, 1)).toBeNull();
        expect(stepTranscriptScale(0.85, -1)).toBeNull();
    });

    it('keeps the column at the composer width when zoomed', () => {
        expect(transcriptScaleSx(1, 800)).toEqual({ maxWidth: 800 });
        expect(transcriptScaleSx(1.25, 800)).toEqual({ zoom: 1.25, maxWidth: 640 });
    });

    it('is one browser-wide setting that open panes and other tabs follow', () => {
        const conversation = renderHook(() => useTranscriptScale());
        const thread = renderHook(() => useTranscriptScale());
        act(() => conversation.result.current[1](1.25));
        expect(thread.result.current[0]).toBe(1.25);
        expect(readLocal('transcript.fontScale')).toBe('1.25');
        act(() => {
            writeLocal('transcript.fontScale', '0.9');
            window.dispatchEvent(new StorageEvent('storage'));
        });
        expect(conversation.result.current[0]).toBe(0.9);
    });

    it('works for the current page when storage is unavailable', () => {
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
        const hook = renderHook(() => useTranscriptScale());
        expect(hook.result.current[0]).toBe(1);
        act(() => hook.result.current[1](1.1));
        expect(hook.result.current[0]).toBe(1.1);
    });
});

describe('TranscriptFontControl', () => {
    const smaller = () => screen.getByRole('button', { name: 'transcriptFont.smaller' });
    const larger = () => screen.getByRole('button', { name: 'transcriptFont.larger' });
    const reset = () => screen.getByRole('button', { name: /^transcriptFont\.reset/ });

    it('is a labelled group that grows, shrinks, resets and disables at the ends', () => {
        render(<TranscriptFontControl />);
        expect(screen.getByRole('group', { name: 'transcriptFont.label' })).toBeTruthy();
        expect(reset().textContent).toBe('100%');
        expect(reset()).toHaveProperty('disabled', true);

        fireEvent.click(larger());
        fireEvent.click(larger());
        expect(reset().textContent).toBe('125%');
        expect(larger()).toHaveProperty('disabled', true);

        fireEvent.click(reset());
        expect(reset().textContent).toBe('100%');
        fireEvent.click(smaller());
        fireEvent.click(smaller());
        expect(reset().textContent).toBe('85%');
        expect(smaller()).toHaveProperty('disabled', true);
        expect(readLocal('transcript.fontScale')).toBe('0.85');
    });
});

import { act, cleanup, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readLocal, writeLocal } from '../utils/storage';
import { readTranscriptScale, readingColumn, stepTranscriptScale, transcriptScaleSx, useTranscriptScale } from './useTranscriptScale';
import { TranscriptFontControl } from '../components/TranscriptFontControl';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

describe('transcript text size', () => {
    it('defaults to 100% and ignores values that are not a step', () => {
        expect(readTranscriptScale()).toBe(1);
        writeLocal('transcript.fontScale', '1.1');
        expect(readTranscriptScale()).toBe(1.1);
        for (const bad of ['3', '2.5', '0.4', '0.95', 'big', '']) {
            writeLocal('transcript.fontScale', bad);
            expect(readTranscriptScale()).toBe(1);
        }
    });

    it('steps within the range and stops at both ends', () => {
        expect(stepTranscriptScale(1, 1)).toBe(1.1);
        expect(stepTranscriptScale(1, -1)).toBe(0.9);
        expect(stepTranscriptScale(2, 1)).toBeNull();
        expect(stepTranscriptScale(0.5, -1)).toBeNull();
    });

    it('keeps the column at the composer width when zoomed', () => {
        expect(transcriptScaleSx(1, 800)).toEqual({ maxWidth: 800 });
        expect(transcriptScaleSx(2, 800)).toEqual({ zoom: 2, maxWidth: 400 });
        expect(transcriptScaleSx(0.5, 800)).toEqual({ zoom: 0.5, maxWidth: 1600 });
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

        for (let i = 0; i < 5; i++) fireEvent.click(larger());
        expect(reset().textContent).toBe('200%');
        expect(larger()).toHaveProperty('disabled', true);

        fireEvent.click(reset());
        expect(reset().textContent).toBe('100%');
        for (let i = 0; i < 5; i++) fireEvent.click(smaller());
        expect(reset().textContent).toBe('50%');
        expect(smaller()).toHaveProperty('disabled', true);
        expect(readLocal('transcript.fontScale')).toBe('0.5');
    });
});

describe('readingColumn', () => {
    it('keeps 800 on normal screens and grows to three quarters of a wide room, up to 1120', () => {
        expect(readingColumn(0)).toBe(800);
        expect(readingColumn(600)).toBe(800);
        expect(readingColumn(1000)).toBe(800);
        expect(readingColumn(1200)).toBe(900);
        expect(readingColumn(1400)).toBe(1050);
        expect(readingColumn(2400)).toBe(1120);
    });
});

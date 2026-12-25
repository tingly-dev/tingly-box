import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import ClaudeCodeQuickConfig from './ClaudeCodeQuickConfig';

vi.mock('@/hooks/useAppLanguage', () => ({ useAppLanguage: () => 'en' }));

describe('WebFetch safety check setting', () => {
    it('starts off and lets the user enable the skip explicitly', () => {
        const setSkip = vi.fn();
        render(<ClaudeCodeQuickConfig prefs={{}} setPrefs={vi.fn()} defaultMode="auto" setDefaultMode={vi.fn()}
            showThinkingSummaries={true} setShowThinkingSummaries={vi.fn()} coAuthoredBy={false} setCoAuthoredBy={vi.fn()}
            skipWebFetchPreflight={false} setSkipWebFetchPreflight={setSkip} />);
        const toggle = screen.getByRole('switch', { name: 'Skip safety check' });
        expect(toggle).not.toBeChecked();
        fireEvent.click(toggle);
        expect(setSkip).toHaveBeenCalledWith(true);
    });

    it('shows both compaction settings without opening Advanced', () => {
        render(<ClaudeCodeQuickConfig prefs={{}} setPrefs={vi.fn()} defaultMode="auto" setDefaultMode={vi.fn()}
            showThinkingSummaries={true} setShowThinkingSummaries={vi.fn()} coAuthoredBy={false} setCoAuthoredBy={vi.fn()}
            skipWebFetchPreflight={false} setSkipWebFetchPreflight={vi.fn()} />);
        expect(screen.getByText('Auto-compact window')).toBeVisible();
        expect(screen.getByText('Auto-compact threshold')).toBeVisible();
        fireEvent.click(screen.getByText('Advanced'));
        expect(screen.getAllByText('Auto-compact window')).toHaveLength(1);
        expect(screen.getAllByText('Auto-compact threshold')).toHaveLength(1);
    });
});

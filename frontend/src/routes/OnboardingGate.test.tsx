import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { lastAgentPath } from '@/features/scenario/lastAgent';
import { allPowerUpFlags } from '@/features/powerUps/flags';
import { lastPage, rememberPage } from './lastPage';
import OnboardingGate from './OnboardingGate';

vi.mock('@/contexts/FeatureFlagsContext', () => ({
    useFeatureFlags: () => ({ flags: allPowerUpFlags(true), loading: false }),
}));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const Destination = () => <div>{useLocation().pathname}</div>;

describe('app landing', () => {
    it.each<[string | null, string]>([
        ['/dashboard/logs', '/dashboard/logs'],
        ['/credentials/tools', '/credentials/tools'],
        ['/dashboard/7d', '/dashboard/7d'],
        ['/projects/folder', '/workspace'],
        [null, '/agent/claude_code'],
        ['/agent/codex', '/agent/codex'],
        ['/agent/cursor', '/agent/claude_code'],
    ])('opens the destination directly when the saved path is %s', (saved, expected) => {
        if (saved) rememberPage(saved);
        render(
            <MemoryRouter initialEntries={['/']}>
                <Routes>
                    <Route path="/" element={<OnboardingGate />} />
                    <Route path="*" element={<Destination />} />
                </Routes>
            </MemoryRouter>,
        );
        expect(screen.getByText(expected)).toBeVisible();
    });

    it('keeps Gateway history separate and skips temporary screens', () => {
        rememberPage('/agent/codex');
        rememberPage('/system');
        for (const path of ['/hub', '/login/token', '/design/new/blank', '/mcp/profile/new', '/more']) {
            rememberPage(path);
        }
        expect(lastPage(allPowerUpFlags(false), true)).toBe('/system');
        expect(lastAgentPath()).toBe('/agent/codex');
        rememberPage('/agent/openai');
        expect(lastPage(allPowerUpFlags(false), true)).toBe('/agent/openai');
    });

    it('waits for the required flag and falls back if disabled', () => {
        rememberPage('/workspace');
        expect(lastPage(allPowerUpFlags(false), true)).toBeNull();
        expect(lastPage(allPowerUpFlags(false), false)).toBe('/agent/claude_code');
        expect(lastPage(allPowerUpFlags(true), false)).toBe('/workspace');
    });

    it('ignores unknown stored destinations', () => {
        localStorage.setItem('layout.lastPage', '//example.org');
        expect(lastPage(allPowerUpFlags(true), false)).toBe('/agent/claude_code');
    });
});

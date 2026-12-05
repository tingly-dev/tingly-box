import { lazy, Suspense } from 'react';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppErrorBoundary, isChunkLoadError, reloadForNewBuild } from './AppErrorBoundary';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? _key }),
}));

const reload = vi.fn();
const staleChunk = new TypeError('Failed to fetch dynamically imported module: http://localhost/assets/DashboardPage-OLD.js');

// A lazy page whose chunk is gone from the server, as after an upgrade.
const MissingPage = lazy(() => Promise.reject(staleChunk));
const Broken = () => { throw new Error('boom'); };

const renderInBoundary = (child: React.ReactNode) => render(
    <AppErrorBoundary>
        <Suspense fallback={<span>loading</span>}>{child}</Suspense>
    </AppErrorBoundary>,
);

beforeEach(() => {
    sessionStorage.clear();
    reload.mockClear();
    vi.stubGlobal('location', { ...window.location, reload });
    vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

describe('AppErrorBoundary', () => {
    it('reloads the page once when a lazy chunk is gone (a tab older than the build)', async () => {
        const { container } = renderInBoundary(<MissingPage />);
        await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
        expect(container.textContent).toBe('');
    });

    it('shows a message with a Reload button when the chunk fails again right after the reload', async () => {
        sessionStorage.setItem('app.chunkReloadAt', String(Date.now()));
        renderInBoundary(<MissingPage />);
        expect(await screen.findByRole('alert')).toHaveTextContent('updated while this tab was open');
        expect(reload).not.toHaveBeenCalled();
        screen.getByRole('button', { name: 'Reload' }).click();
        expect(reload).toHaveBeenCalledTimes(1);
    });

    it('shows a message instead of a blank page for any other render error, without reloading', async () => {
        renderInBoundary(<Broken />);
        expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
        expect(reload).not.toHaveBeenCalled();
    });
});

describe('chunk load errors', () => {
    it.each([
        'Failed to fetch dynamically imported module: http://x/assets/a.js', // Chrome
        'error loading dynamically imported module: http://x/assets/a.js', // Firefox
        'Importing a module script failed.', // Safari
        'Unable to preload CSS for http://x/assets/a.css', // Vite's preload helper
    ])('recognizes %s', (message) => expect(isChunkLoadError(new TypeError(message))).toBe(true));

    it('ignores other errors', () => expect(isChunkLoadError(new Error('boom'))).toBe(false));

    it('does not reload twice within ten seconds', () => {
        expect(reloadForNewBuild(100_000)).toBe(true);
        expect(reloadForNewBuild(105_000)).toBe(false);
        expect(reloadForNewBuild(111_000)).toBe(true);
        expect(reload).toHaveBeenCalledTimes(2);
    });
});

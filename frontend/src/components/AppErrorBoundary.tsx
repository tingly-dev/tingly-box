// AppErrorBoundary: what a render error leaves on screen instead of a blank page.
//
// Pages and parts of them are lazy chunks with content-hashed names. After an
// upgrade the server only has the new build's chunks, so a tab opened before
// it fails to load any chunk it had not fetched yet ("Failed to fetch
// dynamically imported module"). That case reloads the page once: the fresh
// index.html names the new chunks and the URL is already the page asked for.
// If it fails again right after a reload (or for any other error), the
// boundary shows a short message with a Reload button.
//
// Background preloads (routes/routeChunks.ts, lazyView) catch their own
// failures, so only a chunk the page actually needs to render lands here.
import { Component, type ErrorInfo, type ReactNode } from 'react';
import { Box, Button, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';

const CHUNK_ERROR = /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS/i;
const RELOADED_AT = 'app.chunkReloadAt';
// A second chunk failure this soon after the reload is not a stale tab.
const RELOAD_WINDOW_MS = 10_000;

export const isChunkLoadError = (error: unknown) => CHUNK_ERROR.test(error instanceof Error ? error.message : String(error));

const readReloadedAt = () => {
    try {
        return Number(sessionStorage.getItem(RELOADED_AT) ?? 0);
    } catch {
        return 0;
    }
};

// Reloads unless this tab already did so moments ago; true when it reloads.
export const reloadForNewBuild = (now = Date.now()) => {
    if (now - readReloadedAt() < RELOAD_WINDOW_MS) return false;
    try {
        sessionStorage.setItem(RELOADED_AT, String(now));
    } catch {
        // Storage blocked: reload anyway; at worst the next failure shows the message.
    }
    window.location.reload();
    return true;
};

const ErrorPanel = ({ chunk }: { chunk: boolean }) => {
    const { t } = useTranslation();
    return (
        <Box role="alert" sx={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 1.5, minHeight: '60vh', px: 3, textAlign: 'center' }}>
            <Typography variant="h6">{t('appError.title', { defaultValue: 'This page could not load' })}</Typography>
            <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 420 }}>
                {chunk
                    ? t('appError.updated', { defaultValue: 'Tingly Box was updated while this tab was open. Reload to use the new version.' })
                    : t('appError.text', { defaultValue: 'Something went wrong while showing this page.' })}
            </Typography>
            <Button variant="contained" onClick={() => window.location.reload()}>
                {t('appError.reload', { defaultValue: 'Reload' })}
            </Button>
        </Box>
    );
};

interface Props {
    children: ReactNode;
}

interface State {
    error: unknown;
    reloading: boolean;
}

export class AppErrorBoundary extends Component<Props, State> {
    state: State = { error: null, reloading: false };

    static getDerivedStateFromError(error: unknown): Partial<State> {
        return { error };
    }

    componentDidCatch(error: unknown, info: ErrorInfo) {
        if (isChunkLoadError(error) && reloadForNewBuild()) {
            this.setState({ reloading: true });
            return;
        }
        console.error('Render error', error, info.componentStack);
    }

    render() {
        const { error, reloading } = this.state;
        if (error === null) return this.props.children;
        // The page is about to be replaced; keep the boot splash's calm.
        if (reloading) return null;
        return <ErrorPanel chunk={isChunkLoadError(error)} />;
    }
}

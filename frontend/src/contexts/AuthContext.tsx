import type { DesktopSession } from '@/routes/desktopLogin';
import { saveLoginReturn } from '@/routes/returnLocation';
import React, { createContext, useContext, useEffect, useState, useRef, type ReactNode } from 'react';
import { setDesignProjects } from '@/services/designProjects';
import { api } from '@/services/api';
import { authEvents } from '@/services/authState';
import { getControlApiClient } from '@/services/openapi';
import type { components } from '@/client';
import {
    Dialog,
    DialogTitle,
    DialogContent,
    DialogActions,
    Button,
    Typography,
} from '@mui/material';
import { ErrorOutline as ErrorOutlineIcon } from '@/components/icons';
import { elevation } from '@tingly/ui/theme/elevation';
import { radius } from '@tingly/ui/theme/radius';
import { buttonMinWidth } from '@tingly/ui/theme/buttons';
import { iconSize } from '@tingly/ui/theme/iconSize';

/** The global power-up flags the startup token check came back with. */
export type BootFlags = components['schemas']['AuthBootFlags'];

interface AuthContextType {
    token: string | null;
    isAuthenticated: boolean;
    isLoading: boolean;
    /**
     * Flags from the startup validate response, so FeatureFlagsProvider needs
     * no request of its own. Null when the check didn't run or didn't answer
     * with them (no stored token, a /login/<token> link, an older server, a
     * network error): the provider then reads the flags itself.
     */
    bootFlags: BootFlags | null;
    login: (token: string) => Promise<void>;
    logout: () => void;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export const useAuth = () => {
    const context = useContext(AuthContext);
    if (context === undefined) {
        throw new Error('useAuth must be used within an AuthProvider');
    }
    return context;
};

interface AuthProviderProps {
    session?: DesktopSession;
    children: ReactNode;
}

// Extract token from path like /login/xxxx or /login/xxxx/...
const extractTokenFromPath = (pathname: string): string | null => {
    const loginPathMatch = pathname.match(/^\/login\/([^\/]+)\/?/);
    return loginPathMatch ? loginPathMatch[1] : null;
};

// Auth prompt dialog component
const AuthPromptDialog: React.FC<{
    open: boolean;
    onGoToLogin: () => void;
}> = ({ open, onGoToLogin }) => {
    return (
        <Dialog
            open={open}
            onClose={() => {}}
            maxWidth="sm"
            fullWidth
            slotProps={{
                paper: {
                    sx: {
                        borderRadius: radius.card,
                        boxShadow: elevation.overlay,
                    }
                }
            }}
        >
            <DialogTitle sx={{
                display: 'flex',
                alignItems: 'center',
                gap: 1,
                pb: 1,
            }}>
                <ErrorOutlineIcon color="warning" sx={{ fontSize: iconSize.xl }} />
                <Typography variant="h6" component="span">
                    Session Expired
                </Typography>
            </DialogTitle>
            <DialogContent>
                <Typography variant="body1" sx={{
                    color: "text.secondary"
                }}>
                    Your authentication token has expired or is invalid. Please log in again to continue.
                </Typography>
            </DialogContent>
            <DialogActions>
                <Button
                    variant="contained"
                    onClick={onGoToLogin}
                    sx={{ minWidth: buttonMinWidth }}
                >
                    Go to Login
                </Button>
            </DialogActions>
        </Dialog>
    );
};

export const AuthProvider: React.FC<AuthProviderProps> = ({ children, session }) => {
    const [token, setToken] = useState<string | null>(session?.token ?? null);
    const [isLoading, setIsLoading] = useState(!session);
    const [bootFlags, setBootFlags] = useState<BootFlags | null>(session?.flags ?? null);
    const [authPromptOpen, setAuthPromptOpen] = useState(false);

    // Track whether initialization is complete
    // This prevents showing the auth dialog during initial token validation
    const isInitializingRef = useRef(!session);

    // Check both state and localStorage for authentication
    // This prevents race conditions where state hasn't updated yet but token is in storage
    const isAuthenticated = !!token || !!localStorage.getItem('user_auth_token');

    const login = async (newToken: string) => {
        setToken(newToken);
        localStorage.setItem('user_auth_token', newToken);
        setAuthPromptOpen(false);
        // Initialize API instances with the new token
        await api.initialize();
    };

    const logout = () => {
        setDesignProjects([]);
        void fetch('/api/v1/design/api/session', { method: 'DELETE', keepalive: true }).catch(() => {});
        setToken(null);
        localStorage.removeItem('user_auth_token');
    };

    const handleGoToLogin = () => {
        setAuthPromptOpen(false);
        // Save current location for redirect after login
        saveLoginReturn(window.location);
        window.location.href = '/login';
    };

    useEffect(() => {
        if (session) return;
        const initializeAuth = async () => {
            try {
                // Check if we're on the login page with a token path
                // If so, skip AuthContext initialization and let Login component handle it
                if (extractTokenFromPath(window.location.pathname)) {
                    // Mark initialization as complete immediately to avoid showing auth prompt
                    isInitializingRef.current = false;
                    setIsLoading(false);
                    return;
                }

                // Check localStorage for stored token
                const storedToken = localStorage.getItem('user_auth_token');
                let finalToken = null;

                if (storedToken) {
                    finalToken = storedToken;
                }

                // Validate token by making a test API call to the validate endpoint
                if (finalToken && finalToken.trim() !== '') {
                    try {
                        const client = await getControlApiClient();
                        const result = await client.GET('/api/v1/auth/validate', {
                            headers: {
                                'Authorization': `Bearer ${finalToken}`,
                            },
                        });

                        if (result.response.status === 401) {
                            // The server rejected this token: it is stale.
                            localStorage.removeItem('user_auth_token');
                        } else {
                            // Valid, or the server could not answer: a 502/503
                            // from a reverse proxy while tingly-box restarts says
                            // nothing about the token, and dropping it here would
                            // log the user out of every tab. API calls report a
                            // real 401 later (services/authState.ts).
                            if (!result.response.ok) {
                                console.warn('Token validation got HTTP', result.response.status, '- keeping the stored token');
                            }
                            setToken(finalToken);
                            setBootFlags(result.data?.flags ?? null);
                            await api.initialize();
                        }
                    } catch (validateError) {
                        // Validation request failed (network error, server error, etc.)
                        // Don't clear the token - it might be a temporary issue
                        console.error('Token validation error:', validateError);
                        // Set the token anyway - API calls will handle 401s later
                        setToken(finalToken);
                        await api.initialize();
                    }
                }
            } catch (error) {
                console.error('Auth initialization error:', error);
                // Don't remove token on general errors - might be temporary
            } finally {
                // Mark initialization as complete
                isInitializingRef.current = false;
                setIsLoading(false);
            }
        };

        initializeAuth();
    }, [session]);

    // Listen for auth failure events from API layer (401 responses)
    useEffect(() => {
        const unsubscribe = authEvents.onAuthFailure(() => {
            // Only show prompt if:
            // 1. Initialization is complete (don't show for initial invalid token)
            // 2. Not already on login page
            if (!isInitializingRef.current && !window.location.pathname.startsWith('/login')) {
                setToken(null);
                setAuthPromptOpen(true);
            }
        });

        // Storage event for cross-tab sync
        const handleStorageChange = (e: StorageEvent) => {
            if (e.key === 'user_auth_token') {
                if (e.newValue === null) {
                    setToken(null);
                } else if (e.newValue && e.newValue.trim() !== '') {
                    // Logged in (or the token was reset) in another tab: this
                    // tab is authenticated again, so drop its login prompt.
                    setToken(e.newValue);
                    setAuthPromptOpen(false);
                }
            }
        };

        // Custom event for additional cross-tab compatibility
        const handleAuthStateChange = (e: CustomEvent<{ type: 'logout' | 'login'; token?: string }>) => {
            if (e.detail.type === 'logout') {
                setToken(null);
            } else if (e.detail.type === 'login' && e.detail.token) {
                setToken(e.detail.token);
            }
        };

        window.addEventListener('storage', handleStorageChange);
        window.addEventListener('auth-state-change', handleAuthStateChange as EventListener);

        return () => {
            unsubscribe();
            window.removeEventListener('storage', handleStorageChange);
            window.removeEventListener('auth-state-change', handleAuthStateChange as EventListener);
        };
    }, []);

    return (
        <AuthContext.Provider value={{ token, isAuthenticated, isLoading, bootFlags, login, logout }}>
            {children}
            <AuthPromptDialog open={authPromptOpen} onGoToLogin={handleGoToLogin} />
        </AuthContext.Provider>
    );
};

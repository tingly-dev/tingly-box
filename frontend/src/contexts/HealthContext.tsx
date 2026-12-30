import { useAutoRefresh } from '@/hooks/useAutoRefresh';
import React, { createContext, useContext, useState, useCallback, useMemo, type ReactNode } from 'react';
import { api } from '@/services/api';

interface HealthContextType {
    isHealthy: boolean;
    lastCheck: Date | null;
    checking: boolean;
    checkHealth: () => Promise<void>;
    disconnectDialogOpen: boolean;
    showDisconnectDialog: () => void;
    closeDisconnectDialog: () => void;
}

const HealthContext = createContext<HealthContextType | undefined>(undefined);

export const useHealth = () => {
    const context = useContext(HealthContext);
    if (context === undefined) {
        throw new Error('useHealth must be used within a HealthProvider');
    }
    return context;
};

interface HealthProviderProps {
    children: ReactNode;
}

export const HealthProvider: React.FC<HealthProviderProps> = ({ children }) => {
    const [isHealthy, setIsHealthy] = useState(true);
    const [lastCheck, setLastCheck] = useState<Date | null>(null);
    const [checking, setChecking] = useState(false);
    const [disconnectDialogOpen, setDisconnectDialogOpen] = useState(false);

    const checkHealth = useCallback(async () => {
        setChecking(true);
        try {
            const healthy = await api.healthCheck();
            setIsHealthy(healthy);
            setLastCheck(new Date());
            if (healthy) setDisconnectDialogOpen(false);
        } catch (error) {
            console.error('Health check failed:', error);
            setIsHealthy(false);
            setLastCheck(new Date());
        } finally {
            setChecking(false);
        }
    }, []);

    const showDisconnectDialog = useCallback(() => {
        setDisconnectDialogOpen(true);
    }, []);

    const closeDisconnectDialog = useCallback(() => {
        setDisconnectDialogOpen(false);
    }, []);

    // Recheck immediately when a disconnected tab returns to the foreground.
    useAutoRefresh(true, checkHealth, { intervalMs: 30_000, immediate: true, onReturn: true });

    const value = useMemo(() => ({
        isHealthy, lastCheck, checking, checkHealth, disconnectDialogOpen, showDisconnectDialog, closeDisconnectDialog,
    }), [isHealthy, lastCheck, checking, checkHealth, disconnectDialogOpen, showDisconnectDialog, closeDisconnectDialog]);

    return (
        <HealthContext.Provider value={value}>
            {children}
        </HealthContext.Provider>
    );
};

import React, { createContext, useContext, useEffect, useState, useCallback, useMemo } from 'react';
import type { ReactNode } from 'react';
import { api } from '@/services/api';
import { useAuth } from './AuthContext';
import { POWER_UP_FLAGS, allPowerUpFlags, type PowerUpFlag, type PowerUpFlagValues } from '@/constants/powerUpFlags';

interface FeatureFlagsContextType {
    /** Every power-up flag (constants/powerUpFlags.ts), read once and shared. */
    flags: PowerUpFlagValues;
    skillIde: boolean;
    enableGuardrails: boolean;
    enableProjects: boolean;
    enableDesign: boolean;
    enableInfer: boolean;
    enableRemoteHosts: boolean;
    enableTeamRemoteHosts: boolean;
    loading: boolean;
    refresh: () => Promise<void>;
    /**
     * Turns a power-up flag on or off. Every reader (the gear's Power-ups
     * menu, System → Experimental, the nav) sees the new value at once; a
     * rejected write puts the old one back and throws.
     */
    setFlag: (key: PowerUpFlag, value: boolean) => Promise<void>;
}

const FeatureFlagsContext = createContext<FeatureFlagsContextType | undefined>(undefined);

export const useFeatureFlags = () => {
    const context = useContext(FeatureFlagsContext);
    if (!context) {
        throw new Error('useFeatureFlags must be used within FeatureFlagsProvider');
    }
    return context;
};

interface FeatureFlagsProviderProps {
    children: ReactNode;
}

export const FeatureFlagsProvider: React.FC<FeatureFlagsProviderProps> = ({ children }) => {
    const { isLoading: isAuthLoading, bootFlags } = useAuth();
    const [flags, setFlags] = useState<PowerUpFlagValues>(() => allPowerUpFlags(false));
    const [loading, setLoading] = useState(true);

    // Only touches stable setters, so it never needs to be recreated (and the
    // memoized context value below can depend on a stable `refresh`).
    const loadFlags = useCallback(async () => {
        try {
            const values = await Promise.all(POWER_UP_FLAGS.map((key) =>
                api.getScenarioFlag('_global', key).then((r) => r?.data?.value === true, () => false)));
            setFlags(Object.fromEntries(POWER_UP_FLAGS.map((key, i) => [key, values[i]])) as PowerUpFlagValues);
        } catch (error) {
            // Silently fail - flags will default to false
            // Don't log to console to avoid noise during initial auth
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        // Only load flags after auth initialization is complete
        // This prevents 401 errors during initial load which would clear the token
        if (isAuthLoading) return;
        // The startup token check already carried the flags: use them rather
        // than spend another round trip before any gated page can render.
        if (bootFlags) {
            // `=== true`: a field a future server leaves out reads as off,
            // as the flag reads below do, instead of putting undefined in state.
            const boot = bootFlags as Partial<Record<PowerUpFlag, boolean>>;
            setFlags(Object.fromEntries(POWER_UP_FLAGS.map((key) => [key, boot[key] === true])) as PowerUpFlagValues);
            setLoading(false);
            return;
        }
        loadFlags();
    }, [isAuthLoading, bootFlags, loadFlags]);

    const setFlag = useCallback(async (key: PowerUpFlag, value: boolean) => {
        setFlags((prev) => ({ ...prev, [key]: value }));
        try {
            const result = await api.setScenarioFlag('_global', key, value);
            if (!result?.success) throw new Error('Feature update was rejected');
        } catch (error) {
            setFlags((prev) => ({ ...prev, [key]: !value }));
            throw error;
        }
    }, []);

    const refresh = loadFlags;

    const value = useMemo(() => ({
        flags,
        skillIde: flags.skill_ide,
        enableGuardrails: flags.guardrails,
        enableProjects: flags.projects,
        enableDesign: flags.design,
        enableInfer: flags.infer,
        enableRemoteHosts: flags.remote_hosts,
        enableTeamRemoteHosts: flags.team_remote_hosts,
        loading,
        refresh,
        setFlag,
    }), [flags, loading, refresh, setFlag]);

    return (
        <FeatureFlagsContext.Provider value={value}>
            {children}
        </FeatureFlagsContext.Provider>
    );
};

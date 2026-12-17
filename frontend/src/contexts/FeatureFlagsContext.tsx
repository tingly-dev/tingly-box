import React, { createContext, useContext, useEffect, useState, useCallback, useMemo } from 'react';
import type { ReactNode } from 'react';
import { api } from '@/services/api';
import { useAuth } from './AuthContext';

interface FeatureFlagsContextType {
    skillIde: boolean;
    enableGuardrails: boolean;
    enableProjects: boolean;
    enableDesign: boolean;
    loading: boolean;
    refresh: () => Promise<void>;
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
    const [skillIde, setSkillIde] = useState(false);
    const [enableGuardrails, setEnableGuardrails] = useState(false);
    const [enableDesign, setEnableDesign] = useState(false);
    const [enableProjects, setEnableProjects] = useState(false);
    const [loading, setLoading] = useState(true);

    // Only touches stable setters, so it never needs to be recreated (and the
    // memoized context value below can depend on a stable `refresh`).
    const loadFlags = useCallback(async () => {
        try {
            const [skillIdeResult, guardrailsResult, projectsResult, designResult] = await Promise.all([
                api.getScenarioFlag('_global', 'skill_ide'),
                api.getScenarioFlag('_global', 'guardrails'),
                api.getScenarioFlag('_global', 'projects'),
                api.getScenarioFlag('_global', 'design').catch(() => undefined),
            ]);
            setSkillIde(skillIdeResult?.data?.value || false);
            setEnableGuardrails(guardrailsResult?.data?.value || false);
            setEnableDesign(designResult?.data?.value === true);
            setEnableProjects(projectsResult?.data?.value || false);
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
            setSkillIde(bootFlags.skill_ide === true);
            setEnableGuardrails(bootFlags.guardrails === true);
            setEnableProjects(bootFlags.projects === true);
            setEnableDesign(bootFlags.design === true);
            setLoading(false);
            return;
        }
        loadFlags();
    }, [isAuthLoading, bootFlags, loadFlags]);

    const refresh = loadFlags;

    const value = useMemo(() => ({
        skillIde, enableGuardrails, enableProjects, enableDesign, loading, refresh,
    }), [skillIde, enableGuardrails, enableProjects, enableDesign, loading, refresh]);

    return (
        <FeatureFlagsContext.Provider value={value}>
            {children}
        </FeatureFlagsContext.Provider>
    );
};

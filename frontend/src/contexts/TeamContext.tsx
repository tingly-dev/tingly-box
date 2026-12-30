import React, {createContext, useCallback, useContext, useEffect, useMemo, useRef, useState} from 'react';
import type {ReactNode} from 'react';
import {api} from '@/services/api';
import type {Team} from '@/types/team';

interface TeamContextType {
    teams: Team[];
    loading: boolean;
    error: string;
    refresh: () => Promise<void>;
}

const TeamContext = createContext<TeamContextType | undefined>(undefined);

export const useTeamContext = () => {
    const context = useContext(TeamContext);
    if (!context) throw new Error('useTeamContext must be used within TeamProvider');
    return context;
};

/**
 * This box's Teams only: the dashboard, usage and identity filters know
 * nothing of a remote host's Teams (.design/team-remote-hosts.md Q4).
 */
export const useLocalTeams = (): Team[] => {
    const {teams} = useTeamContext();
    return useMemo(() => teams.filter((team) => !team.origin), [teams]);
};

export const TeamProvider: React.FC<{children: ReactNode}> = ({children}) => {
    const [teams, setTeams] = useState<Team[]>([]);
    const [loading, setLoading] = useState(true);

    const [error, setError] = useState('');
    // `loading` means "no list yet": it covers the first read and a retry after
    // it failed. A refresh after a team action keeps the list on screen and
    // swaps it when the answer arrives, so pages gated on `loading` (the Team
    // page, Team keys, Usage) don't unmount and lose scroll and dialogs.
    const loaded = useRef(false);
    const refresh = useCallback(async () => {
        if (!loaded.current) setLoading(true);
        try {
            const result = await api.listTeams();
            if (result.success) {
                setTeams(result.data?.teams || []);
                loaded.current = true;
                setError('');
            } else {
                setError(result.error?.message || 'Unable to load teams');
            }
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => { void refresh(); }, [refresh]);

    return <TeamContext.Provider value={{teams, loading, error, refresh}}>{children}</TeamContext.Provider>;
};

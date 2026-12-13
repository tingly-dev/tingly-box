import { useSyncExternalStore } from 'react';
import { setSyncedItem } from '@/services/uiPrefs';
import { getHiddenScenarios } from './scenarioRegistry';

const key = 'feature.teamEnabled';
function subscribe(notify: () => void) {
    window.addEventListener('storage', notify);
    window.addEventListener(key, notify);
    return () => {
        window.removeEventListener('storage', notify);
        window.removeEventListener(key, notify);
    };
}

// Before the dedicated switch, Team was stored in the hidden list. Respect
// that choice until the first explicit toggle, without uploading defaults.
function enabled() {
    const saved = localStorage.getItem(key);
    return saved === null ? !getHiddenScenarios().has('team') : saved === 'true';
}

export const useTeamEnabled = () => useSyncExternalStore(subscribe, enabled);

export function toggleTeam() {
    setSyncedItem(key, String(!enabled()));
    window.dispatchEvent(new Event(key));
}

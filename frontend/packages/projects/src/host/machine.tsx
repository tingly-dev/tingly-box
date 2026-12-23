import { createContext, useContext, useEffect, useEffectEvent, type ReactNode } from 'react';

// Which machine the page below works on, for the calls deep in it that name
// no entity (the model list): a remote host's project or folder page sets
// its host (.design/remote-hosts.md D14). Calls that name an id need nothing:
// the id says where it lives. Undefined is this machine.
const Machine = createContext<string | undefined>(undefined);

export function MachineProvider({ host, children }: { host: string | undefined; children: ReactNode }) {
    return <Machine.Provider value={host}>{children}</Machine.Provider>;
}

/** The remote host the page works on; undefined for this machine. */
export function useMachine(): string | undefined {
    return useContext(Machine);
}

/** Returning to a remote page is a foreground visit. SSE retries alone stay passive. */
export function useRemoteResume(reload: () => void) {
    const host = useMachine();
    const resume = useEffectEvent(reload);
    useEffect(() => {
        if (!host) return;
        const onVisible = () => {
            if (document.visibilityState === 'visible') resume();
        };
        document.addEventListener('visibilitychange', onVisible);
        return () => document.removeEventListener('visibilitychange', onVisible);
    }, [host]);
}

// Which project a pane of the project page shows, and where its own URL
// parameters live (.design/projects-split-view.md). Alone, or as the top
// pane, a page reads the router; the bottom pane reads the `split.` keys.
import { createContext, useCallback, useContext, useMemo } from 'react';
import { useParams, useSearchParams, type NavigateOptions } from 'react-router-dom';
import { paneParams, withPaneParams } from '../../utils/splitView';

export interface PaneScope {
    id: string;
    /** Prefix of this pane's URL parameters ('' for the top pane). */
    prefix: string;
    /** Prefix of its floating windows' remembered places, so two panes' windows do not stack. */
    storagePrefix: string;
    /** Set while two panes show: close this one. */
    onClose?: () => void;
    /** Where closing this pane leads (set while two panes show). */
    closeTo?: string;
    /** The tab names the top pane's project; the bottom pane's yields to it. */
    titlePriority: number;
}

const PaneScopeContext = createContext<PaneScope | null>(null);
export const PaneScopeProvider = PaneScopeContext.Provider;

type SetParams = (fn: (p: URLSearchParams) => URLSearchParams, opts?: NavigateOptions) => void;

/** The page's project and its own URL parameters, wherever it shows. */
export function usePaneRoute(): { id: string; params: URLSearchParams; setParams: SetParams; scope: PaneScope | null } {
    const scope = useContext(PaneScopeContext);
    const route = useParams();
    const [all, setAll] = useSearchParams();
    const prefix = scope?.prefix ?? '';
    const params = useMemo(() => (prefix ? paneParams(all, prefix) : all), [all, prefix]);
    const setParams = useCallback<SetParams>((fn, opts) => {
        setAll((cur) => (prefix ? withPaneParams(cur, prefix, fn(paneParams(cur, prefix))) : fn(cur)), opts);
    }, [setAll, prefix]);
    return { id: scope?.id ?? route.id ?? '', params, setParams, scope };
}

// The catalog as Model Select's Infer cards read it: install state, RAM fit
// and running job per model. Read when an Infer provider's models show, again
// whenever an install ends, and after the tab comes back from being hidden
// for a while (an install may have finished elsewhere). A slower, older
// response never replaces a newer one.
import { useCallback, useEffect, useRef, useState } from 'react';
import { usePageVisibility } from '@/hooks/usePageVisibility';
import { inferApi, type CatalogEntry } from './inferApi';
import { inferJobs } from './jobStore';

export function useInferCatalog(active: boolean): { entries: Map<string, CatalogEntry>; reload: () => void } {
    const [entries, setEntries] = useState<Map<string, CatalogEntry>>(() => new Map());
    const seq = useRef(0);
    const reload = useCallback(() => {
        const mine = ++seq.current;
        inferApi.catalog().then(
            (list) => { if (mine === seq.current) setEntries(new Map(list.map((e) => [e.name ?? '', e]))); },
            () => { /* the cards fall back to "not installed"; Install reports the error */ },
        );
    }, []);
    useEffect(() => {
        if (!active) return;
        reload();
        void inferJobs.load();
        return inferJobs.onFinish(reload);
    }, [active, reload]);
    usePageVisibility(() => { if (active) reload(); });
    return { entries, reload };
}

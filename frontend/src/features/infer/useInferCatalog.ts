// The catalog as Model Select's Infer cards read it: install state, RAM fit
// and running job per model. Read when an Infer provider's models show, and
// again whenever an install ends.
import { useCallback, useEffect, useState } from 'react';
import { inferApi, type CatalogEntry } from './inferApi';
import { inferJobs } from './jobStore';

export function useInferCatalog(active: boolean): { entries: Map<string, CatalogEntry>; reload: () => void } {
    const [entries, setEntries] = useState<Map<string, CatalogEntry>>(() => new Map());
    const reload = useCallback(() => {
        inferApi.catalog().then(
            (list) => setEntries(new Map(list.map((e) => [e.name ?? '', e]))),
            () => { /* the cards fall back to "not installed"; Install reports the error */ },
        );
    }, []);
    useEffect(() => {
        if (!active) return;
        reload();
        void inferJobs.load();
        return inferJobs.onFinish(reload);
    }, [active, reload]);
    return { entries, reload };
}

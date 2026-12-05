// lazyView: a component whose code is its own chunk, fetched the first time
// one renders (or when preload() asks earlier). Until it arrives the caller's
// fallback shows. Once loaded, a new instance renders it straight away, with
// no Suspense round, so a page that preloads it never shows the fallback and
// tests that preload it in their setup stay synchronous.
import { lazy, Suspense, useState, type ComponentType, type ReactNode } from 'react';

export function lazyView<P extends object>(load: () => Promise<{ default: ComponentType<P> }>) {
    let loaded: ComponentType<P> | null = null;
    let pending: Promise<{ default: ComponentType<P> }> | null = null;
    const preload = () => {
        pending ??= load().then((m) => {
            loaded = m.default;
            return m;
        });
        return pending;
    };
    const Lazy = lazy(preload);
    const View = ({ fallback, ...props }: P & { fallback: ReactNode }) => {
        // Fixed per instance: switching from the lazy element to the loaded
        // one would remount the subtree and drop its state.
        const [Ready] = useState(() => loaded);
        if (Ready) return <Ready {...(props as unknown as P)} />;
        return (
            <Suspense fallback={fallback}>
                <Lazy {...(props as unknown as P)} />
            </Suspense>
        );
    };
    return { View, preload };
}

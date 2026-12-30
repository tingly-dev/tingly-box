import { Suspense, useState, type ReactElement } from 'react';

// Keep the editor mounted after first use so it can finish its exit transition
// and retain tool settings between sessions.
export function DeferredEditor({ children }: { children: ReactElement<{ open: boolean }> }) {
    const [opened, setOpened] = useState(false);
    if (!opened) {
        if (!children.props.open) return null;
        setOpened(true);
    }
    return <Suspense fallback={null}>{children}</Suspense>;
}

import { useEffect, useState } from 'react';
import { useMediaQuery } from '@mui/material';
import { media } from '@tingly/ui/theme/responsive';

const STORAGE_KEY = 'layout.sidebarCollapsed';

// Desktop layouts narrower than this (a Wails window at its default size, a
// half-screen browser) start with the sidebar collapsed, so the content keeps
// its width.
// Below MUI's md breakpoint the whole nav is a drawer, so this doesn't apply.
// A first-time user (no saved preference yet) always starts expanded — the
// sidebar is how they discover the agent pages, so it must not be hidden on
// their very first screen.
const NARROW_DESKTOP_QUERY = media.between('md', 'lg');

export const useSidebarCollapsed = () => {
    const [collapsed, setCollapsed] = useState<boolean>(() => localStorage.getItem(STORAGE_KEY) === 'true');
    // Only persist after the user has made a choice, so "no preference yet"
    // stays distinguishable from "chose expanded".
    const [hasPref, setHasPref] = useState<boolean>(() => localStorage.getItem(STORAGE_KEY) !== null);
    const narrow = useMediaQuery(NARROW_DESKTOP_QUERY) && hasPref;
    // Expanding by hand in a narrow window lasts for this session only — the
    // saved preference is about wide windows.
    const [expandedWhileNarrow, setExpandedWhileNarrow] = useState(false);

    useEffect(() => {
        if (hasPref) localStorage.setItem(STORAGE_KEY, String(collapsed));
    }, [collapsed, hasPref]);

    return {
        collapsed: narrow ? !expandedWhileNarrow : collapsed,
        toggle: () => {
            if (narrow) return setExpandedWhileNarrow((prev) => !prev);
            setHasPref(true);
            setCollapsed((prev) => !prev);
        },
    };
};

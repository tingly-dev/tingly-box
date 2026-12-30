import { Box, GlobalStyles } from '@mui/material';
import { fullViewportHeight } from '@tingly/ui/theme/viewport';
import { useEffect, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Outlet, useLocation } from 'react-router-dom';
import { MoreHoriz } from '@/components/icons';
import { menuMemory } from '@/layout/menuMemory';
import { resolveActiveActivity } from '@/layout/activeActivity';
import { useActivityItems } from '@/layout/useActivityItems';
import type { LayoutProps } from '@/layout/types';
import { syncUiPrefs } from '@/services/uiPrefs';
import { PhoneShellContext } from '@tingly/ui/hooks/usePhoneShell';
import { phoneShellStyles } from '@tingly/ui/theme/phone';
import { MobileTabBar } from './MobileTabBar';
import { hasSubPages, subPageGroups } from './mobileSubPages';
import { activeTab, buildTabs } from './mobileTabs';
import { SubPageSwitcher } from './SubPageSwitcher';
import { usePhoneShellBody } from './usePhoneShellBody';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { phonePageInset } from '@tingly/ui/theme/page';

// Workspace pages lay themselves out edge to edge; every other page is a
// padded, scrolling column. (Same split as the desktop Layout.)
const isWorkspacePath = (path: string) => /^\/design\/[^/]+$/.test(path) || path === '/workspace' || path === '/projects' || path.startsWith('/projects/');

/** The phone's frame: the page above, three tabs below. Pages without a phone version render as they are, in one column. */
export default function MobileShell({ children }: LayoutProps) {
    const { t } = useTranslation();
    const { pathname, search } = useLocation();
    const items = useActivityItems(pathname.startsWith('/dashboard/users') ? search : '', pathname);

    useEffect(() => { void syncUiPrefs(); }, []);
    usePhoneShellBody();

    const tabs = useMemo(
        () => buildTabs(items, { label: t('mobile.more.tab'), icon: <MoreHoriz sx={{ fontSize: iconSize.lg }} /> }),
        [items, t],
    );
    const saved = menuMemory.activity();
    const active = activeTab(tabs, items, pathname, saved);
    // The desktop secondary sidebar has no room on a phone: an activity with several pages gets a switcher bar instead.
    const activity = pathname === '/more' ? undefined : items.find((item) => item.key === resolveActiveActivity(items, pathname, saved));
    const subPages = subPageGroups(activity, pathname);
    const editGroups = activity?.key === 'scenario' ? subPageGroups(activity, pathname, true) : undefined;
    // A phone session is a pushed screen: the composer owns the bottom edge,
    // so the tab bar (and the activity switcher) step aside until Back.
    const inSession = pathname.startsWith('/projects/') && (new URLSearchParams(search).has('thread') || new URLSearchParams(search).has('session'));

    return (
        <PhoneShellContext.Provider value>
            <GlobalStyles styles={phoneShellStyles} />
            {/* The shell fills the visible viewport; only the page under the
                tab bar scrolls, never the document itself. */}
            <GlobalStyles styles={{ 'html, body': { overflow: 'hidden' } }} />
            <Box sx={{ display: 'flex', flexDirection: 'column', ...fullViewportHeight, overflow: 'hidden' }}>
                {!inSession && activity && hasSubPages(subPages) && <SubPageSwitcher title={activity.label} groups={subPages} editGroups={editGroups} />}
                <Box
                    component="main"
                    sx={isWorkspacePath(pathname)
                        ? { flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', overflow: 'hidden' }
                        : { flex: 1, minHeight: 0, overflowX: 'hidden', overflowY: 'auto', ...phonePageInset }}
                >
                    {children ?? <Outlet />}
                </Box>
                {!inSession && <MobileTabBar tabs={tabs} active={active} />}
            </Box>
        </PhoneShellContext.Provider>
    );
}

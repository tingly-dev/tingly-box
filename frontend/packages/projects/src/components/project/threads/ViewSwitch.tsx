import { useState, type ReactNode } from 'react';
import { ToggleButton, ToggleButtonGroup, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { readLocal, writeLocal } from '../../../utils/storage';
import { Kanban, ViewList } from '../../icons';
import { radius } from '@tingly/ui/theme/radius';
import { fontSizes } from '@tingly/ui/theme/fonts';

/** A list, or a board with a lane per status. */
export type ThreadsView = 'list' | 'board';
const VIEW_KEY = 'overview.view';

function readView(): ThreadsView {
    const v = readLocal(VIEW_KEY);
    // The board once had two orientations ('vertical' and 'horizontal', and 'kanban' before them); it is one now.
    return v === 'board' || v === 'vertical' || v === 'horizontal' || v === 'kanban' ? 'board' : 'list';
}

/** How a project's threads are laid out in the Overview, remembered per browser; the list until chosen. */
export function useThreadsView(): [ThreadsView, (v: ThreadsView) => void] {
    const [view, setView] = useState<ThreadsView>(readView);
    return [view, (v) => {
        writeLocal(VIEW_KEY, v);
        setView(v);
    }];
}

/** The List | Board switch. */
export function ViewSwitch({ view, onChange }: { view: ThreadsView; onChange: (v: ThreadsView) => void }) {
    const { t } = useTranslation('projects');
    const button = (value: ThreadsView, label: string, icon: ReactNode) => (
        <Tooltip title={label}>
            <ToggleButton value={value} aria-label={label} sx={{ p: 0.5, border: 0, borderRadius: radius.row, color: 'text.disabled', '& svg': { fontSize: 18 }, '&.Mui-selected': { color: 'text.primary', bgcolor: 'action.selected' } }}>
                {icon}
            </ToggleButton>
        </Tooltip>
    );
    return (
        <ToggleButtonGroup exclusive size="small" value={view} aria-label={t('overview.view.label')} onChange={(_, v: ThreadsView | null) => v && onChange(v)} sx={{ gap: 0.25 }}>
            {button('list', t('overview.view.list'), <ViewList />)}
            {button('board', t('overview.view.board'), <Kanban />)}
        </ToggleButtonGroup>
    );
}

/** What the Threads tab lists: its threads, or their issues and PRs (`.design/projects-threads-tab.md`). */
export type ThreadsBy = 'threads' | 'links';
export const BY_KEY = 'overview.by';

/** The stored view; before there was one, an Issues & PRs tab choice (it was a tab of its own) reads as that view. */
function storedBy(): ThreadsBy {
    const v = readLocal(BY_KEY);
    if (v === 'links' || v === 'threads') return v;
    return readLocal('overview.tab') === 'links' ? 'links' : 'threads';
}

/** The Threads | Issues & PRs choice, remembered per browser; threads until chosen. A band window opens on the view it was asked for and remembers nothing. */
export function useThreadsBy(asked?: ThreadsBy, remember = true): [ThreadsBy, (v: ThreadsBy) => void] {
    const [by, setBy] = useState<ThreadsBy>(() => asked ?? storedBy());
    return [by, (v) => {
        if (remember) writeLocal(BY_KEY, v);
        setBy(v);
    }];
}

/** The Threads | Issues & PRs switch, each with its count, at the start of the tab's toolbar. */
export function BySwitch({ by, onChange, threads, links }: { by: ThreadsBy; onChange: (v: ThreadsBy) => void; threads: number; links: number }) {
    const { t } = useTranslation('projects');
    const button = (value: ThreadsBy, label: string) => (
        <ToggleButton value={value} sx={{ px: 1, py: 0.25, border: 0, borderRadius: radius.row, fontSize: fontSizes.sm, textTransform: 'none', whiteSpace: 'nowrap', color: 'text.secondary', '&.Mui-selected': { color: 'text.primary', bgcolor: 'action.selected' } }}>{label}</ToggleButton>
    );
    return (
        <ToggleButtonGroup exclusive size="small" value={by} aria-label={t('overview.by.label')} onChange={(_, v: ThreadsBy | null) => v && onChange(v)} sx={{ gap: 0.25 }}>
            {button('threads', t('overview.by.threads', { count: threads }))}
            {button('links', t('overview.by.links', { count: links }))}
        </ToggleButtonGroup>
    );
}

// The Projects home's Recent tab: one line per open thread, the ones that
// wait on the user first, with what each asks; a project whose coordinator
// waits on decision cards is one waiting line of its own. Each line says, with
// a badge, the project or folder it lives in (.design/workspace-onboarding.md).
import { useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { isFolder, type ProjectSummary, type Thread } from '../../client';
import { useProjectsHost } from '../../host/ProjectsHost';
import { threadLocation } from '../../notifications/engine';
import { folderName, timeAgo } from '../../utils/format';
import { needsUser, recentOrder, type WaitingCoordinator } from '../../hooks/useRecentThreads';
import { Folder, Stack } from '../icons';
import { ThreadStateMark } from '../project/threads/threadStatus';
import { iconSize } from '@tingly/ui/theme/iconSize';

/** Rows before "Show more"; the rest wait behind it. */
export const RECENT_SHOWN = 6;

type Row = { kind: 'thread'; thread: Thread; at: string; waits: boolean } | { kind: 'coordinator'; c: WaitingCoordinator; at: string; waits: true };

/** Threads and waiting coordinators in one list: what waits on the user first, then the newest. */
export function recentRows(threads: Thread[], coordinators: WaitingCoordinator[]): Row[] {
    const rows: Row[] = [
        ...coordinators.map((c): Row => ({ kind: 'coordinator', c, at: c.at, waits: true })),
        ...[...threads].sort(recentOrder).map((thread): Row => ({ kind: 'thread', thread, at: thread.updated_at, waits: needsUser(thread) })),
    ];
    return rows.sort((a, b) => Number(b.waits) - Number(a.waits) || b.at.localeCompare(a.at));
}

/** The project or folder a line belongs to, with its kind's icon. */
function PlaceBadge({ place }: { place: ProjectSummary | undefined }) {
    if (!place) return null;
    const folder = isFolder(place);
    return (
        <Box component="span" data-place={folder ? 'folder' : 'project'}
            sx={{ flexShrink: 1, minWidth: 0, maxWidth: 200, display: 'inline-flex', alignItems: 'center', gap: 0.5, px: 0.75, py: 0.125, borderRadius: radius.chip, bgcolor: 'action.hover', color: 'text.secondary', fontSize: fontSizes.micro }}>
            {folder ? <Folder sx={{ fontSize: iconSize.xs }} /> : <Stack sx={{ fontSize: iconSize.xs }} />}
            <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{folder ? place.name || folderName(place.path ?? '') : place.name}</Box>
        </Box>
    );
}

function Line({ status, title, strong, place, detail, at, onOpen }: { status: string; title: string; strong: boolean; place: ProjectSummary | undefined; detail?: ReactNode; at: string; onOpen: () => void }) {
    const { i18n } = useTranslation('projects');
    return (
        <ButtonBase onClick={onOpen} sx={{ width: '100%', display: 'flex', gap: 1.25, alignItems: 'center', px: 2, py: 1.1, textAlign: 'left', '&:hover': { bgcolor: 'action.hover' } }}>
            <ThreadStateMark status={status} />
            <Typography noWrap title={title} sx={{ flexShrink: 1, minWidth: 0, maxWidth: '40%', fontSize: fontSizes.base, fontWeight: strong ? 600 : 500 }}>{title}</Typography>
            <PlaceBadge place={place} />
            <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.primary' }}>{detail}</Typography>
            <Typography sx={{ flexShrink: 0, fontSize: fontSizes.micro, color: 'text.secondary' }}>{timeAgo(at, i18n.language)}</Typography>
        </ButtonBase>
    );
}

export function RecentThreads({ threads, coordinators, places, onlyNeeds }: {
    threads: Thread[];
    coordinators: WaitingCoordinator[];
    places: Map<string, ProjectSummary>;
    onlyNeeds: boolean;
}) {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    const [all, setAll] = useState(false);
    const rows = recentRows(threads, coordinators);
    const list = onlyNeeds ? rows.filter((r) => r.waits) : rows;
    if (list.length === 0) {
        return <Typography sx={{ py: 4, textAlign: 'center', fontSize: fontSizes.md, color: 'text.secondary' }}>{t('workspaceHome.recentEmpty')}</Typography>;
    }
    const shown = all ? list : list.slice(0, RECENT_SHOWN);
    return (
        <>
            <Box component="ul" aria-label={t('workspaceHome.tabRecent')} sx={{ m: 0, p: 0, listStyle: 'none', border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
                {shown.map((row, i) => (
                    <Box component="li" key={row.kind === 'thread' ? row.thread.id : `coordinator-${row.c.project.id}`} sx={{ borderTop: i ? 1 : 0, borderColor: 'divider' }}>
                        {row.kind === 'coordinator' ? (
                            <Line status="waiting" strong title={t('workspaceHome.coordinator')} place={row.c.project} at={row.at}
                                detail={`${t('workspaceHome.decisions', { count: row.c.open })}${row.c.question ? ` — ${row.c.question}` : ''}`}
                                onOpen={() => navigate(paths.project(row.c.project.id))} />
                        ) : (
                            <Line status={row.thread.status} strong={row.waits} title={row.thread.title} place={places.get(row.thread.project_id)} at={row.at}
                                detail={row.waits ? row.thread.wait_reason : undefined}
                                onOpen={() => {
                                    const place = places.get(row.thread.project_id);
                                    if (place) navigate(threadLocation(paths, place, row.thread));
                                }} />
                        )}
                    </Box>
                ))}
            </Box>
            {list.length > RECENT_SHOWN && (
                <Button size="small" color="inherit" sx={{ mt: 0.5, color: 'text.secondary' }} onClick={() => setAll(!all)}>
                    {all ? t('workspaceHome.fewer') : t('workspaceHome.more', { count: list.length - RECENT_SHOWN })}
                </Button>
            )}
        </>
    );
}

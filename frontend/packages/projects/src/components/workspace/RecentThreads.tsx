// The Workspace home's Recent tab: one line per open thread, the ones that
// wait on the user first, with what each asks (.design/workspace-onboarding.md).
import { useState } from 'react';
import { Box, Button, ButtonBase, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { ProjectSummary, Thread } from '../../client';
import { useProjectsHost } from '../../host/ProjectsHost';
import { threadLocation } from '../../notifications/engine';
import { folderName, timeAgo } from '../../utils/format';
import { needsUser } from '../../hooks/useRecentThreads';
import { ThreadStateMark } from '../project/threadStatus';

/** Rows before "Show more"; the rest wait behind it. */
export const RECENT_SHOWN = 6;

const placeName = (p: ProjectSummary | undefined) => (p ? p.name || folderName(p.path ?? '') : '');

export function RecentThreads({ threads, places, onlyNeeds }: { threads: Thread[]; places: Map<string, ProjectSummary>; onlyNeeds: boolean }) {
    const { t, i18n } = useTranslation('projects');
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    const [all, setAll] = useState(false);
    const list = onlyNeeds ? threads.filter(needsUser) : threads;
    if (list.length === 0) {
        return <Typography sx={{ py: 4, textAlign: 'center', fontSize: fontSizes.md, color: 'text.secondary' }}>{t('workspaceHome.recentEmpty')}</Typography>;
    }
    const shown = all ? list : list.slice(0, RECENT_SHOWN);
    return (
        <>
            <Box component="ul" aria-label={t('workspaceHome.tabRecent')} sx={{ m: 0, p: 0, listStyle: 'none', border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
                {shown.map((th, i) => {
                    const place = places.get(th.project_id);
                    const asks = needsUser(th);
                    return (
                        <Box component="li" key={th.id} sx={{ borderTop: i ? 1 : 0, borderColor: 'divider' }}>
                            <ButtonBase
                                onClick={() => { if (place) navigate(threadLocation(paths, place, th)); }}
                                sx={{ width: '100%', display: 'flex', gap: 1.25, alignItems: 'center', px: 2, py: 1.1, textAlign: 'left', '&:hover': { bgcolor: 'action.hover' } }}
                            >
                                <ThreadStateMark status={th.status} />
                                <Typography noWrap title={th.title} sx={{ flexShrink: 1, minWidth: 0, maxWidth: '45%', fontSize: fontSizes.base, fontWeight: asks ? 600 : 500 }}>{th.title}</Typography>
                                <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                                    · {placeName(place)}
                                    {asks && th.wait_reason && <Box component="span" sx={{ color: 'text.primary' }}> — {th.wait_reason}</Box>}
                                </Typography>
                                <Typography sx={{ flexShrink: 0, fontSize: fontSizes.micro, color: 'text.secondary' }}>{timeAgo(th.updated_at, i18n.language)}</Typography>
                            </ButtonBase>
                        </Box>
                    );
                })}
            </Box>
            {list.length > RECENT_SHOWN && (
                <Button size="small" color="inherit" sx={{ mt: 0.5, color: 'text.secondary' }} onClick={() => setAll(!all)}>
                    {all ? t('workspaceHome.fewer') : t('workspaceHome.more', { count: list.length - RECENT_SHOWN })}
                </Button>
            )}
        </>
    );
}

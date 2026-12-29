import { Box, Card, CardActionArea, IconButton, Tooltip, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { ProjectSummary } from '../../client';
import { useProjectsHost } from '../../host/ProjectsHost';
import { timeAgo } from '../../utils/format';
import { setProjectStarred } from '../../hooks/projectListStore';
import { useNotify } from '../../hooks/useNotify';
import { Branch, Pause, Settings, Star, StarBorder } from '../icons';
import { ThreadStateMark } from './threads/threadStatus';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { quietIconSx } from '@tingly/ui/theme/states';
import { transition } from '@tingly/ui/theme/motion';

/** The card's corner buttons: quiet until hovered, like the sidebar's row star. */
const CORNER_BUTTON_SX = { ...quietIconSx, '& svg': { fontSize: iconSize.sm } } as const;

export function ProjectCard({ p }: { p: ProjectSummary }) {
    const { t, i18n } = useTranslation('projects');
    const navigate = useNavigate();
    const { paths: routes } = useProjectsHost();
    const notify = useNotify();
    const c = p.threads;
    // A project created without directories used to arrive as null.
    const repos = p.repos ?? [];
    const counts = [
        { key: 'waiting', n: c.waiting },
        { key: 'failed', n: c.failed },
        { key: 'ready', n: c.ready },
        { key: 'working', n: c.working },
    ];
    return (
        <Card variant="outlined" sx={{
            position: 'relative',
            borderRadius: radius.card,
            '&:hover': { borderColor: 'text.disabled' },
            // The corner shows a set star always; the rest waits for hover or
            // focus, and touch screens (no hover) always show it.
            '&:hover .card-corner-btn, &:focus-within .card-corner-btn': { opacity: 1 },
            '@media (hover: none)': { '& .card-corner-btn': { opacity: 1 } },
        }}>
            <CardActionArea onClick={() => navigate(routes.project(p.id))} sx={{ p: 2.25, height: '100%', display: 'flex', flexDirection: 'column', alignItems: 'stretch', justifyContent: 'flex-start' }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    <Typography variant="h5" noWrap sx={{ flex: 1 }}>{p.name}</Typography>
                    {/* Room for the corner, whose buttons sit outside the link (a button cannot sit inside one). */}
                    <Box aria-hidden sx={{ width: p.paused ? 76 : 56, flexShrink: 0 }} />
                </Box>
                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5, minHeight: 40, display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
                    {p.goal || t('projects.noGoal')}
                </Typography>
                {/* What needs you, in one quiet line: a dot per state that has threads. */}
                <Box sx={{ display: 'flex', columnGap: 1.5, rowGap: 0.5, flexWrap: 'wrap', mt: 1.5, minHeight: 20, fontSize: fontSizes.sm }}>
                    {counts.filter((x) => x.n > 0).map((x) => (
                        <Box key={x.key} component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, color: x.key === 'waiting' ? 'text.primary' : 'text.secondary', fontWeight: x.key === 'waiting' ? 600 : 400 }}>
                            <ThreadStateMark status={x.key} />
                            {x.n} {t(`overview.group.${x.key}`)}
                        </Box>
                    ))}
                </Box>
                {repos.length > 0 && (
                    <Typography variant="caption" color="text.secondary" noWrap sx={{ mt: 0.75, display: 'flex', alignItems: 'center', gap: 0.5 }}>
                        <Branch sx={{ fontSize: iconSize.xs }} />{repos.map((r) => r.path.split('/').pop()).join(' · ')}
                    </Typography>
                )}
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>{t('projects.updated', { time: timeAgo(p.updated_at, i18n.language) })}</Typography>
            </CardActionArea>
            <Box sx={{ position: 'absolute', top: 14, right: 12, display: 'flex', alignItems: 'center', gap: 0.25 }}>
                {p.paused && <Pause sx={{ fontSize: iconSize.sm, mr: 0.5 }} color="warning" />}
                <Tooltip title={p.starred ? t('common.unstar') : t('common.star')}>
                    <IconButton
                        className="card-corner-btn"
                        size="small"
                        aria-label={p.starred ? t('common.unstar') : t('common.star')}
                        aria-pressed={p.starred}
                        onClick={() => void setProjectStarred(p.id, !p.starred).catch((e: Error) => notify(e.message, 'error'))}
                        sx={{ ...CORNER_BUTTON_SX, opacity: p.starred ? 1 : 0, transition: transition('opacity'), '&:focus-visible': { opacity: 1 }, ...(p.starred && { color: 'primary.main' }) }}
                    >
                        {p.starred ? <Star /> : <StarBorder />}
                    </IconButton>
                </Tooltip>
                <Tooltip title={t('projectSettings.title')}>
                    <IconButton
                        className="card-corner-btn"
                        size="small"
                        aria-label={t('projectSettings.title')}
                        onClick={() => navigate(`${routes.project(p.id)}?settings=basic`)}
                        sx={{ ...CORNER_BUTTON_SX, opacity: 0, transition: transition('opacity'), '&:focus-visible': { opacity: 1 } }}
                    >
                        <Settings />
                    </IconButton>
                </Tooltip>
            </Box>
        </Card>
    );
}

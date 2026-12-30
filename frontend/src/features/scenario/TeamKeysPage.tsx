import { Alert, Box, Button, Chip, Paper, Stack, Typography } from '@mui/material';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import CreateSharingKeyButton from './components/CreateSharingKeyButton';
import PageHeader from '@tingly/ui/components/PageHeader';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import SharingKeysTable, { type SharingKey } from '@/features/team/SharingKeysTable';
import { useTeamContext } from '@/contexts/TeamContext';
import { useNotify } from '@/hooks/useNotify';
import { useSharingKeyActions } from './hooks/useSharingKeyActions';
import { api } from '@/services/api';
import { groupByTeam, teamPath } from '@/utils/team';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { content } from '@tingly/ui/theme/content';
import { tableCardSx, tableHeaderBarSx, tableTitleSx } from '@tingly/ui/theme/table';
import SharingKeysList from '@/features/team/SharingKeysList';
import { useNarrow } from '@tingly/ui/hooks/useNarrow';

/**
 * Every Sharing Key on this instance, grouped by the Team it belongs to.
 * Keys are Team-scoped credentials (.design/team.md), so this is an overview
 * of the per-Team lists rather than a Team-less global list: each section
 * creates keys into its own Team, and moving a key is the only way across.
 */
const TeamKeysPage = () => {
    const { t } = useTranslation();
    const narrow = useNarrow();
    const notify = useNotify();
    const { teams, loading: teamsLoading } = useTeamContext();
    const [keys, setKeys] = useState<SharingKey[]>([]);
    const [totalKeys, setTotalKeys] = useState(0);
    const [keysLoading, setKeysLoading] = useState(true);

    const loadKeys = useCallback(async () => {
        const result = await api.listTeamKeys(undefined, { limit: 500 });
        if (result.success && result.data) {
            setKeys(result.data.tokens || []);
            setTotalKeys(result.data.total ?? result.data.tokens?.length ?? 0);
        } else {
            notify.error(result.error?.message || t('sharingKeys.loadFailed'));
        }
        setKeysLoading(false);
    }, [notify, t]);

    useEffect(() => { void loadKeys(); }, [loadKeys]);

    const { tableProps, openCreate, dialogs } = useSharingKeyActions({ teams, onChanged: loadKeys });

    // Every Team (empty ones too, so each can take a first key). The backend
    // guarantees every key has an existing Team, so there is no unmatched group.
    const groups = useMemo(() => groupByTeam(keys, teams, (key) => key.team_id).groups, [teams, keys]);

    return (
        <PageLayout loading={teamsLoading || keysLoading}>
            <Stack spacing={content.space.stack}>
                <PageHeader
                    title={t('sharingKeys.teamKeysTitle')}
                    subtitle={t('sharingKeys.allSubtitle', { keys: totalKeys, teams: teams.length })}
                />

                <Alert
                    severity="info"
                    variant="outlined"
                    sx={{ py: 0.25, alignItems: 'center', '& .MuiAlert-message': { py: 0.5 } }}
                >
                    <Typography variant="body2">{t('teams.allKeysScopeSummary')}</Typography>
                </Alert>

                {/* One table card per Team (`tableCardSx`): the Team's name row is the
                    card's header bar, its keys the full-width table
                    (`.design/table-flattening.md`, option B). */}
                <Stack spacing={2}>
                    {groups.map(({ team, items: teamKeys }) => (
                        <Paper key={team.id} elevation={0} sx={tableCardSx}>
                            <Box sx={{ ...tableHeaderBarSx, justifyContent: 'flex-start', gap: 1, rowGap: 1 }}>
                                <Typography
                                    variant="h6"
                                    sx={narrow ? { ...tableTitleSx, color: 'primary.main', textDecoration: 'none', '&:hover': { textDecoration: 'underline' } } : tableTitleSx}
                                    {...(narrow ? { component: Link, to: teamPath(team), 'aria-label': `${t('sharingKeys.openTeam')}: ${team.name}` } : {})}
                                >
                                    {team.name}
                                </Typography>
                                <Typography variant="caption" sx={{ fontFamily: fontMono, color: 'text.secondary' }}>
                                    {team.origin ? `${team.origin.host_name} · ${team.slug}` : team.slug}
                                </Typography>
                                <Chip label={teamKeys.length} size="small" color="primary" variant="outlined" sx={{ height: content.chipHeight.md, minWidth: content.chipHeight.md, fontSize: fontSizes.micro }} />
                                {!team.enabled && (
                                    <Chip label={t('teams.inactive')} size="small" color="warning" variant="outlined" sx={{ height: content.chipHeight.md, fontSize: fontSizes.micro }} />
                                )}
                                <Box sx={{ flex: 1 }} />
                                {/* Narrow: the Team's name is the link (no separate Open Team button), so the row keeps just Create. */}
                                {!narrow && (
                                    <Button component={Link} to={teamPath(team)} size="small">
                                        {t('sharingKeys.openTeam')}
                                    </Button>
                                )}
                                <CreateSharingKeyButton team={team} variant="outlined" size="small" onClick={() => openCreate(team)} />
                            </Box>
                            {!team.enabled && teamKeys.length > 0 && (
                                <Typography variant="body2" sx={{ color: 'warning.main', px: 2.5, pt: 1.5 }}>
                                    {t('teams.disabledHint')}
                                </Typography>
                            )}
                            {teamKeys.length > 0 ? (
                                narrow
                                    ? <SharingKeysList tokens={teamKeys} {...tableProps} plain />
                                    : <SharingKeysTable tokens={teamKeys} {...tableProps} />
                            ) : (
                                // One quiet line instead of a full empty-state card per
                                // Team: the Create button is already on the header row.
                                <Typography variant="body2" sx={{ color: 'text.secondary', px: 2.5, py: 1.5 }}>
                                    {t('sharingKeys.emptyTeam')}
                                </Typography>
                            )}
                        </Paper>
                    ))}
                </Stack>
            </Stack>
            {dialogs}
        </PageLayout>
    );
};

export default TeamKeysPage;

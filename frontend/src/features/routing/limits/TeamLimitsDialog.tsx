import {Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, Divider, Stack} from '@mui/material';
import {useId, useMemo, useState} from 'react';
import {useTranslation} from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import {useNotify} from '@/hooks/useNotify';
import LimitsLiveStatus from './LimitsLiveStatus';
import PolicyLimitsFields from './PolicyLimitsFields';
import {useLimitsStatus} from './useLimitsStatus';
import {teamLimitStore, usePolicyDraft} from './usePolicyDraft';
import {hostTeamId, teamHost} from '@/utils/team';
import {api} from '@/services/api';

interface TeamLimitsDialogProps {
    open: boolean;
    onClose: () => void;
    teamId: string;
    teamName: string;
}

/**
 * One entry point for a Team's caps: the whole team together, and what each
 * member gets by default. Both save together; an emptied block clears its policy.
 */
export default function TeamLimitsDialog(props: TeamLimitsDialogProps) {
    const titleId = useId();
    const {t} = useTranslation();
    return (
        <Dialog open={props.open} onClose={props.onClose} maxWidth="sm" fullWidth aria-labelledby={titleId}>
            <DialogHeader title={t('limits.team.title', {team: props.teamName})} titleId={titleId}
                          closeLabel={t('common.close')} onClose={props.onClose}/>
            <TeamLimitsBody {...props}/>
        </Dialog>
    );
}

function TeamLimitsBody({open, onClose, teamId}: TeamLimitsDialogProps) {
    const {t} = useTranslation();
    const notify = useNotify();
    const wholeStore = useMemo(() => teamLimitStore(teamId, 'team'), [teamId]);
    const memberStore = useMemo(() => teamLimitStore(teamId, 'team_member'), [teamId]);
    const whole = usePolicyDraft('team', teamId, open, wholeStore);
    const member = usePolicyDraft('team_member', teamId, open, memberStore);
    const [saving, setSaving] = useState(false);
    // A remote Team is `<host>~<id>`; its host's status names it by its own id.
    const host = teamHost(teamId);
    const loadStatus = useMemo(() => () => api.getTeamLimitsStatus(host), [host]);
    const status = useLimitsStatus(open, loadStatus);
    const wholeEntry = status.find((s) => s.key === `team:${hostTeamId(teamId)}`);
    const loading = whole.loading || member.loading;

    const handleSave = async () => {
        setSaving(true);
        const [a, b] = await Promise.all([whole.save(), member.save()]);
        setSaving(false);
        if (a?.success && b?.success) {
            notify.success(t('limits.saved'));
            onClose();
        } else {
            notify.error(t('limits.saveFailed'));
        }
    };

    return (
        <>
            <DialogContent>
                <Stack spacing={2.5} sx={{pt: 1}}>
                    <Alert severity="info">{t('limits.team.explain')}</Alert>
                    {loading ? <CircularProgress size={20}/> : (
                        <>
                            <LimitsLiveStatus entry={wholeEntry}/>
                            <PolicyLimitsFields title={t('limits.team.whole')} hint={t('limits.team.wholeHint')}
                                                value={whole.draft} onChange={whole.setDraft}/>
                            <Divider/>
                            <PolicyLimitsFields title={t('limits.team.member')} hint={t('limits.team.memberHint')}
                                                value={member.draft} onChange={member.setDraft}/>
                        </>
                    )}
                </Stack>
            </DialogContent>
            <DialogActions>
                <Button onClick={onClose}>{t('limits.cancel')}</Button>
                <Button variant="contained" disabled={loading || saving} onClick={handleSave}>{t('limits.save')}</Button>
            </DialogActions>
        </>
    );
}

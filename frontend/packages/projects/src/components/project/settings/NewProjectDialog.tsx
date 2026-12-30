import { useEffect, useState, type ReactNode } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Project } from '../../../client';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useHostName } from '../../../host/ProjectsHost';
import { directoryPayload, RepoField, type DirectoryConfig, type RepoEntry } from './RepoField';
import { fontWeights } from '@tingly/ui/theme/text';

interface Props {
    open: boolean;
    onClose: () => void;
    /** What the project will start from (GET /projects/defaults); the line
     * is left out until it is read. */
    defaults?: Project | null;
    onEditDefaults?: () => void;
    onCreate: (v: { name: string; goal: string; directories: DirectoryConfig[]; primary_repo_path: string }) => Promise<void>;
    /** A remote host to create it on (its directories are that host's); this machine by default. */
    host?: string;
}

/** Only the name is required: a project can be created first and filled in
 * as the work takes shape. */
export function NewProjectDialog({ open, onClose, onCreate, defaults, onEditDefaults, host }: Props) {
    const { t } = useTranslation('projects');
    const hostName = useHostName(host);
    const [name, setName] = useState('');
    const [goal, setGoal] = useState('');
    const [repos, setRepos] = useState<RepoEntry[]>([]);
    const [primary, setPrimary] = useState('');
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        if (open) {
            setName('');
            setGoal('');
            setRepos([]);
            setPrimary('');
        }
    }, [open]);

    const submit = async () => {
        if (!name.trim()) return;
        setBusy(true);
        try {
            await onCreate({ name: name.trim(), goal: goal.trim(), ...directoryPayload(repos, primary) });
            onClose();
        } catch {
            // the caller already reported it
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
            <DialogTitle>{hostName ? t('projects.newOn', { name: hostName }) : t('projects.new')}</DialogTitle>
            <DialogContent>
                <Stack spacing={2.5} sx={{ pt: 1 }}>
                    <TextField
                        label={t('project.name')}
                        placeholder={t('project.namePlaceholder')}
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        autoFocus
                        fullWidth
                        onKeyDown={(e) => e.key === 'Enter' && void submit()}
                        helperText={t('project.nameHelp')}
                    />
                    <TextField
                        label={t('project.goal')}
                        placeholder={t('project.goalPlaceholder')}
                        value={goal}
                        onChange={(e) => setGoal(e.target.value)}
                        fullWidth
                        helperText={t('project.goalHelp')}
                    />
                    <Box>
                        <Typography variant="body2" sx={{ fontWeight: fontWeights.semibold, color: 'text.primary', mb: 0.25 }}>{t('project.repos')}</Typography>
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 1 }}>{t('project.reposHelp')}</Typography>
                        <RepoField host={host} value={repos} onChange={setRepos} primary={primary} onPrimaryChange={setPrimary} />
                    </Box>
                    {defaults && <DefaultsLine defaults={defaults} onEdit={onEditDefaults} />}
                </Stack>
            </DialogContent>
            <DialogActions>
                <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                <Button variant="contained" onClick={() => void submit()} disabled={!name.trim() || busy}>{t('project.create')}</Button>
            </DialogActions>
        </Dialog>
    );
}

// What a new project starts with, in a line: permissions, thread model, how
// many threads run at once, and whatever lets work happen without the user.
// The values are the real ones (the mode, the model id), with a link to the
// project defaults where they are set.
function DefaultsLine({ defaults, onEdit }: { defaults: Project; onEdit?: () => void }) {
    const { t } = useTranslation('projects');
    const code = (v: string) => <Box component="span" sx={{ fontFamily: fontMono, color: 'text.primary' }}>{v}</Box>;
    const parts: ReactNode[] = [
        code(defaults.thread_permission_mode || 'auto'),
        defaults.thread_model ? code(defaults.thread_model) : t('projectDefaults.connectionModel'),
        t('projectDefaults.threadsAtOnce', { count: defaults.max_running_threads }),
    ];
    if (defaults.auto_start_requests) parts.push(t('projectDefaults.autoStartOn'));
    const github = defaults.github_auto ?? [];
    if (github.length > 0) parts.push(t('projectDefaults.githubOn', { groups: github.map((g) => t(`projectSettings.githubGroups.${g}`)).join(', ') }));
    return (
        <Box data-testid="defaults-line" sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1.5, py: 1, borderRadius: radius.row, bgcolor: 'action.hover' }}>
            <Typography variant="body2" color="text.secondary" sx={{ flex: 1, minWidth: 0 }}>
                {t('projectDefaults.startsWith')}{' '}
                {parts.map((part, i) => <Box component="span" key={i}>{i > 0 && ' · '}{part}</Box>)}
            </Typography>
            {onEdit && <Button size="small" onClick={onEdit} sx={{ flexShrink: 0 }}>{t('projectDefaults.edit')}</Button>}
        </Box>
    );
}

import { useState } from 'react';
import { Box, Button, Chip, IconButton, MenuItem, Select, TextField, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type components, type Project } from '../../client';
import { Branch, Close, OpenInNew, Warning } from '../icons';
import { DirectoryPicker } from '../common/DirectoryPicker';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

export interface RepoEntry {
    root: string;
    branch: string;
    dirty?: boolean;
    /** A Git repository with no commits yet: shared mode only, for now. */
    empty?: boolean;
    kind: 'git' | 'directory';
    workspace_mode: 'shared' | 'worktree';
    /** The web page of the repository's remote, when it has one. */
    remote_url?: string;
}

export type DirectoryConfig = components['schemas']['DirectorySpec'];
export type DirectoryProject = Pick<Project, 'primary_repo_path' | 'repos' | 'disable_worktree'>;
export function projectDirectories(project: DirectoryProject): RepoEntry[] {
    // A project created before directory settings (or through the API alone) has no repos yet.
    return (project.repos ?? []).map((r) => ({ root: r.path, branch: r.base_branch, kind: r.kind ?? 'git', workspace_mode: r.kind === 'directory' ? 'shared' : r.workspace_mode ?? (project.disable_worktree ? 'shared' : 'worktree'), remote_url: r.remote_url }));
}
export function directoryPayload(entries: RepoEntry[], primary: string) {
    return { directories: entries.map((r): DirectoryConfig => ({ path: r.root, workspace_mode: r.kind === 'directory' ? 'shared' : r.workspace_mode })), primary_repo_path: primary };
}
export function primaryPath(project: DirectoryProject) { return project.primary_repo_path ?? project.repos?.[0]?.path ?? ''; }

/** The branch's page, on GitHub only: other hosts spell it differently. A detached HEAD has none. */
export function branchURL(remote: string | undefined, branch: string) {
    if (!remote?.startsWith('https://github.com/') || !branch || branch === 'HEAD') return undefined;
    return `${remote}/tree/${branch.split('/').map(encodeURIComponent).join('/')}`;
}

/** Makes a chip a link that opens in a new tab, when there is somewhere to go. */
const newTab = (href?: string) => href ? { clickable: true, component: 'a' as const, href, target: '_blank', rel: 'noopener noreferrer' } : {};

const mono = { fontFamily: fontMono } as const;

/**
 * Adds local directories by path. Each path is inspected and shown as the
 * root the threads will use. Picking a directory adds it immediately; a typed
 * path keeps the Add button.
 */
export function RepoField({ value, onChange, primary = value[0]?.root ?? '', onPrimaryChange }: { value: RepoEntry[]; onChange: (v: RepoEntry[]) => void; primary?: string; onPrimaryChange?: (p: string) => void }) {
    const { t } = useTranslation('projects');
    const [path, setPath] = useState('');
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const [browsing, setBrowsing] = useState(false);

    const add = async (p: string) => {
        const target = p.trim();
        if (!target) return;
        setBusy(true);
        setError(null);
        try {
            const r = await unwrap(api.POST('/api/v1/projects/directories/inspect', { body: { path: target } }));
            if (!r.ok || !r.root || (r.kind !== 'git' && r.kind !== 'directory')) {
                setError(r.error ?? t('repo.invalid'));
                setPath(target);
                return;
            }
            if (!value.some((v) => v.root === r.root)) {
                // A repository with no commits cannot branch a worktree yet, so
                // it starts shared; the mode can be switched after a commit.
                const mode = r.kind === 'directory' || r.empty ? 'shared' : 'worktree';
                onChange([...value, { root: r.root, branch: r.branch ?? '', kind: r.kind, workspace_mode: mode, dirty: r.dirty, empty: r.empty, remote_url: r.remote_url }]);
                if (!value.length) onPrimaryChange?.(r.root);
            }
            setPath('');
        } catch (e) {
            setError((e as Error).message);
            setPath(target);
        } finally {
            setBusy(false);
        }
    };

    return (
        <Box>
            {value.map((r, i) => (
                <Box key={r.root} sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: { xs: 0.75, sm: 1 }, rowGap: 0.75, py: 0.75, px: 1.25, mb: 0.75, border: 1, borderColor: 'divider', borderRadius: radius.row }}>
                    <Typography sx={{ ...mono, fontSize: fontSizes.base, flex: 1, flexBasis: { xs: '100%', sm: 0 }, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: 'text.primary' }} title={r.root}>
                        {r.root}
                    </Typography>
                    {r.kind === 'git' && <Box sx={{ width: { xs: 'auto', sm: 116 }, maxWidth: { xs: 120, sm: 'none' }, flexShrink: 0, minWidth: 0, display: 'flex', alignItems: 'center', gap: 0.5 }}>
                        <Tooltip title={branchURL(r.remote_url, r.branch) ? t('repo.baseOnRemote', { host: 'GitHub' }) : t('repo.baseHint')}>
                            <Chip size="small" variant="outlined" icon={<Branch sx={{ fontSize: 14 }} />} label={r.branch} title={r.branch} {...newTab(branchURL(r.remote_url, r.branch))}
                                sx={{ ...mono, fontSize: fontSizes.sm, minWidth: 0, maxWidth: '100%', '& .MuiChip-label': { overflow: 'hidden', textOverflow: 'ellipsis', px: 0.75 } }} />
                        </Tooltip>
                        {r.remote_url && (
                            <Tooltip title={r.remote_url}>
                                <IconButton size="small" component="a" href={r.remote_url} target="_blank" rel="noopener noreferrer" aria-label={t('repo.openRemote', { url: r.remote_url })}
                                    sx={{ flexShrink: 0, width: { xs: 32, sm: 24 }, height: { xs: 32, sm: 24 }, border: 1, borderColor: 'divider', borderRadius: radius.chip, color: 'text.secondary' }}>
                                    <OpenInNew sx={{ fontSize: 14 }} />
                                </IconButton>
                            </Tooltip>
                        )}
                    </Box>}
                    {r.dirty && (
                        <Tooltip title={t('repo.dirtyHint')}>
                            <Warning sx={{ fontSize: 16 }} color="warning" />
                        </Tooltip>
                    )}
                    {r.empty && (
                        <Tooltip title={t('repo.emptyHint')}>
                            <Chip size="small" variant="outlined" color="warning" label={t('repo.noCommits')} sx={{ fontSize: fontSizes.sm }} />
                        </Tooltip>
                    )}
                    <Select size="small" value={r.workspace_mode} disabled={r.kind !== 'git'} inputProps={{ 'aria-label': `${t('repo.mode')} ${r.root}` }} onChange={(e) => onChange(value.map((v, j) => j === i ? { ...v, workspace_mode: e.target.value as RepoEntry['workspace_mode'] } : v))}
                        sx={{ width: { xs: 124, sm: 176 }, flexShrink: 0 }}>
                        <MenuItem value="shared">{t('threadSettings.workspace.shared')}</MenuItem>
                        {r.kind === 'git' && <MenuItem value="worktree">{t('threadSettings.workspace.worktree')}</MenuItem>}
                    </Select>
                    {onPrimaryChange && <Button size="small" onClick={() => onPrimaryChange(r.root)} disabled={primary === r.root} sx={{ minWidth: { xs: 88, sm: 96 }, flexShrink: 0 }}>{t(primary === r.root ? 'repo.primary' : 'repo.makePrimary')}</Button>}
                    <IconButton size="small" onClick={() => { const remaining = value.filter((_, j) => j !== i); onChange(remaining); if (primary === r.root) onPrimaryChange?.(remaining[0]?.root ?? ''); }} aria-label={t('common.delete')} sx={{ flexShrink: 0 }}>
                        <Close fontSize="small" />
                    </IconButton>
                </Box>
            ))}
            <Box sx={{ display: 'flex', gap: 1 }}>
                <TextField
                    size="small"
                    fullWidth
                    value={path}
                    onChange={(e) => setPath(e.target.value)}
                    onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault();
                            void add(path);
                        }
                    }}
                    placeholder={t('repo.placeholder')}
                    error={!!error}
                    helperText={error ?? undefined}
                    slotProps={{ htmlInput: { style: { ...mono, fontSize: fontSizes.base }, spellCheck: false } }}
                />
                <Button variant="outlined" onClick={() => setBrowsing(true)} sx={{ flexShrink: 0, height: 40 }}>{t('directory.browse')}</Button>
                <Button variant="outlined" onClick={() => void add(path)} disabled={!path.trim() || busy} sx={{ flexShrink: 0, height: 40 }}>
                    {t('repo.add')}
                </Button>
            </Box>
            {/* Picking a folder is the decision to add it, as in AddWorkdirDialog. */}
            {browsing && <DirectoryPicker onClose={() => setBrowsing(false)} onSelect={(selected) => { setError(null); setBrowsing(false); void add(selected); }} />}
        </Box>
    );
}

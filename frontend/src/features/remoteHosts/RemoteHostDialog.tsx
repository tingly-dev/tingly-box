import { useEffect, useRef, useState } from 'react';
import {
    Alert,
    Autocomplete,
    Box,
    Button,
    CircularProgress,
    Collapse,
    Dialog,
    DialogActions,
    DialogContent,
    Stack,
    TextField,
    ToggleButton,
    ToggleButtonGroup,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import Surface from '@tingly/ui/components/Surface';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { remoteHostsApi } from './api';
import type {
    RemoteAuth,
    RemoteHostInput,
    RemoteHostStatus,
    RemoteSSHConfigHost,
    RemoteTestResult,
} from './types';
import { RemoteStateLabel } from './RemoteStateLabel';

interface Props {
    open: boolean;
    host?: RemoteHostStatus;
    onClose: () => void;
    onSaved: (host: RemoteHostStatus) => void;
}

/**
 * Add or edit a remote host. The normal way is a Host alias from the local
 * ~/.ssh/config: its host, user, port, keys and jump host are resolved on
 * every connect, so the form only asks for the alias and the remote token
 * (settings that would override that live under Advanced). Manual fields stay
 * for hosts the config does not describe. Secrets are write-only: on edit an
 * empty field keeps the stored value.
 */
export default function RemoteHostDialog({ open, host, onClose, onSaved }: Props) {
    const { t } = useTranslation();
    const editing = !!host;

    const [name, setName] = useState('');
    const [sshHost, setSshHost] = useState('');
    const [port, setPort] = useState('22');
    const [user, setUser] = useState('');
    const [auth, setAuth] = useState<RemoteAuth>('agent');
    const [identityFile, setIdentityFile] = useState('');
    const [knownHostsFile, setKnownHostsFile] = useState('');
    const [endpoint, setEndpoint] = useState('127.0.0.1:12580');
    // Where Team members reach this host's /tingly/team (.design/team-remote-hosts.md Q3).
    const [teamBaseUrl, setTeamBaseUrl] = useState('');
    const [token, setToken] = useState('');
    const [passphrase, setPassphrase] = useState('');
    const [password, setPassword] = useState('');
    const [proxyUrl, setProxyUrl] = useState('');
    const [proxyPassword, setProxyPassword] = useState('');
    const [sshConfigHost, setSshConfigHost] = useState('');
    const [advanced, setAdvanced] = useState(false);

    const [sshHosts, setSshHosts] = useState<RemoteSSHConfigHost[] | null>(null);
    const [sshConfigPath, setSshConfigPath] = useState('');
    const [sshConfigError, setSshConfigError] = useState('');

    const [test, setTest] = useState<RemoteTestResult | null>(null);
    const [trustFingerprint, setTrustFingerprint] = useState<string | null>(null);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);

    // The host list polls every few seconds; only opening the dialog (or a
    // different host) may reset the fields being typed.
    const latest = useRef(host);
    latest.current = host;

    useEffect(() => {
        if (!open) return;
        const h = latest.current;
        setName(h?.name ?? '');
        setSshHost(h?.ssh_host ?? '');
        setPort(String(h?.ssh_port || 22));
        setUser(h?.ssh_user ?? '');
        setAuth(h?.ssh_auth ?? 'agent');
        setIdentityFile(h?.identity_file ?? '');
        setKnownHostsFile(h?.known_hosts_file ?? '');
        setProxyUrl(h?.proxy_url ?? '');
        setProxyPassword('');
        setEndpoint(h?.endpoint ?? '127.0.0.1:12580');
        setTeamBaseUrl(h?.team_base_url ?? '');
        setSshConfigHost(h?.ssh_config_host ?? '');
        setToken('');
        setPassphrase('');
        setPassword('');
        setTest(null);
        setTrustFingerprint(null);
        setError('');
        setBusy(false);
        // A configured proxy lives under Advanced; open it so it is not hidden.
        setAdvanced(!!h?.proxy_url);
        setSshHosts(null);
        setSshConfigError('');
    }, [open, host?.id]);

    useEffect(() => {
        if (!open) return;
        let alive = true;
        remoteHostsApi
            .sshConfig()
            .then((res) => {
                if (!alive) return;
                setSshHosts(res.hosts ?? []);
                setSshConfigPath(res.path ?? '');
            })
            .catch((e) => {
                if (!alive) return;
                setSshConfigError((e as Error).message);
                setSshHosts([]);
            });
        return () => {
            alive = false;
        };
    }, [open]);

    const input = (): RemoteHostInput => ({
        name: name.trim(),
        enabled: true,
        ssh: {
            host: sshConfigHost ? '' : sshHost.trim(),
            port: sshConfigHost ? 0 : Number(port) || 22,
            user: sshConfigHost ? '' : user.trim(),
            auth,
            identity_file: !sshConfigHost && auth === 'key' ? identityFile.trim() : undefined,
            known_hosts_file: knownHostsFile.trim() || undefined,
            ssh_config_host: sshConfigHost || undefined,
            proxy_url: proxyUrl.trim() || undefined,
        },
        remote: { scheme: 'http', endpoint: endpoint.trim() },
        team_base_url: teamBaseUrl.trim(),
        token: token || undefined,
        key_passphrase: auth === 'key' && passphrase ? passphrase : undefined,
        password: auth === 'password' && password ? password : undefined,
        proxy_password: proxyUrl.trim() && proxyPassword ? proxyPassword : undefined,
    });

    const validate = (): string | null => {
        if (!sshConfigHost) {
            if (!sshHost.trim()) return t('remoteHosts.dialog.hostRequired');
            if (!user.trim()) return t('remoteHosts.dialog.userRequired');
            if (auth === 'key' && !identityFile.trim()) return t('remoteHosts.dialog.identityRequired');
        }
        const proxy = proxyUrl.trim();
        if (proxy && !/^socks5h?:\/\//i.test(proxy)) return t('remoteHosts.dialog.proxyScheme');
        if (!editing && !token) return t('remoteHosts.dialog.tokenRequired');
        return null;
    };

    const runTest = async () => {
        const invalid = validate();
        if (invalid) {
            setError(invalid);
            return;
        }
        setBusy(true);
        setError('');
        try {
            const result = host
                ? await remoteHostsApi.testExisting(host.id)
                : await remoteHostsApi.testNew(input());
            setTest(result);
            setTrustFingerprint(result.state === 'needs_trust' ? result.fingerprint ?? null : null);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    const save = async (trust?: string) => {
        const invalid = validate();
        if (invalid) {
            setError(invalid);
            return;
        }
        setBusy(true);
        setError('');
        try {
            const body = input();
            const saved = editing
                ? await remoteHostsApi.update(host.id, body)
                : await remoteHostsApi.create(body);
            if (trust) {
                await remoteHostsApi.trust(saved.host.id, trust);
            }
            onSaved(saved.host);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    const chosen = sshHosts?.find((h) => h.alias === sshConfigHost);
    const picked: RemoteSSHConfigHost | null = sshConfigHost ? chosen ?? { alias: sshConfigHost } : null;

    // Config mode: everything ssh owns is hidden; Advanced holds the few
    // settings that can differ (name, endpoint, host keys, auth override).
    const teamUrlField = (
        <TextField size="small" fullWidth label={t('remoteHosts.dialog.teamBaseUrl')} value={teamBaseUrl}
                   onChange={(e) => setTeamBaseUrl(e.target.value)} placeholder="https://tb.example.com"
                   helperText={t('remoteHosts.dialog.teamBaseUrlHelp')} />
    );

    // A SOCKS5 proxy for the first hop (the jump host when the alias has one).
    const proxyFields = (
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
            <TextField size="small" fullWidth label={t('remoteHosts.dialog.proxy')} value={proxyUrl}
                       onChange={(e) => setProxyUrl(e.target.value)} placeholder="socks5://user@proxy:1080"
                       helperText={t('remoteHosts.dialog.proxyHelp')} />
            <TextField size="small" fullWidth type="password" label={t('remoteHosts.dialog.proxyPassword')} value={proxyPassword}
                       onChange={(e) => setProxyPassword(e.target.value)} disabled={!proxyUrl.trim()}
                       placeholder={editing && host?.has_proxy_password ? t('remoteHosts.dialog.keepSecret') : ''} />
        </Stack>
    );

    const advancedFields = (
        <Stack spacing={2}>
            <TextField size="small" fullWidth label={t('remoteHosts.dialog.name')} value={name} onChange={(e) => setName(e.target.value)} placeholder={picked?.alias ?? 'dev-box'} />
            {teamUrlField}
            <TextField size="small" fullWidth label={t('remoteHosts.dialog.knownHosts')} value={knownHostsFile} onChange={(e) => setKnownHostsFile(e.target.value)} placeholder="~/.ssh/known_hosts" />
            {proxyFields}
            <Box>
                <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.75 }}>
                    {t('remoteHosts.dialog.auth')}
                </Typography>
                <ToggleButtonGroup size="small" exclusive value={auth} onChange={(_, v: RemoteAuth | null) => v && setAuth(v)} fullWidth>
                    <ToggleButton value="agent">{t('remoteHosts.dialog.authAgent')}</ToggleButton>
                    <ToggleButton value="key">{t('remoteHosts.dialog.authKey')}</ToggleButton>
                    <ToggleButton value="password">{t('remoteHosts.dialog.authPassword')}</ToggleButton>
                </ToggleButtonGroup>
            </Box>
            {auth === 'key' && (
                <TextField
                    size="small"
                    fullWidth
                    type="password"
                    label={t('remoteHosts.dialog.passphrase')}
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                    placeholder={editing && host?.has_passphrase ? t('remoteHosts.dialog.keepSecret') : ''}
                    helperText={t('remoteHosts.dialog.keyFromConfig')}
                />
            )}
            {auth === 'password' && (
                <TextField size="small" fullWidth type="password" label={t('remoteHosts.dialog.password')} value={password} onChange={(e) => setPassword(e.target.value)} placeholder={editing && host?.has_password ? t('remoteHosts.dialog.keepSecret') : ''} />
            )}
        </Stack>
    );

    const title = editing ? t('remoteHosts.dialog.editTitle') : t('remoteHosts.dialog.addTitle');

    return (
        <Dialog open={open} onClose={busy ? undefined : onClose} fullWidth maxWidth="sm">
            <DialogHeader title={title} titleId="remote-host-dialog-title" closeLabel={t('common.close')} onClose={onClose} closeDisabled={busy} />
            <DialogContent>
                <Stack spacing={2} sx={{ pt: 1 }}>
                    <Typography variant="body2" color="text.secondary">
                        {t('remoteHosts.dialog.intro')}
                    </Typography>

                    <Autocomplete
                        size="small"
                        options={sshHosts ?? []}
                        loading={sshHosts === null}
                        value={picked}
                        getOptionLabel={(option) => option.alias}
                        isOptionEqualToValue={(a, b) => a.alias === b.alias}
                        noOptionsText={sshConfigError ? t('remoteHosts.dialog.sshConfigUnreadable') : t('remoteHosts.dialog.sshConfigEmpty')}
                        onChange={(_, value) => {
                            if (!value) {
                                // Manual mode keeps whatever was filled in.
                                setSshConfigHost('');
                                return;
                            }
                            setSshConfigHost(value.alias);
                            setSshHost(value.host_name ?? '');
                            setUser(value.user ?? '');
                            setPort(String(value.port || 22));
                        }}
                        renderOption={(props, option) => {
                            const { key, ...rest } = props;
                            return (
                                <Box component="li" key={key} {...rest}>
                                    <Box sx={{ minWidth: 0, flex: 1 }}>
                                        <Typography variant="body2" noWrap sx={{ fontWeight: 500 }}>{option.alias}</Typography>
                                        <Typography variant="caption" color="text.secondary" noWrap component="div">
                                            {option.error
                                                ? option.error
                                                : `${option.user ?? ''}@${option.host_name ?? option.alias}:${option.port ?? 22}${option.proxy_jump ? ` · ${t('remoteHosts.dialog.sshConfigJump', { jump: option.proxy_jump })}` : ''}`}
                                        </Typography>
                                    </Box>
                                </Box>
                            );
                        }}
                        renderInput={(params) => (
                            <TextField
                                {...params}
                                label={t('remoteHosts.dialog.sshConfig')}
                                placeholder={sshConfigPath || '~/.ssh/config'}
                                helperText={sshConfigError ? t('remoteHosts.dialog.sshConfigUnreadable') : t('remoteHosts.dialog.sshConfigHint')}
                            />
                        )}
                    />

                    {picked ? (
                        <>
                            <Surface variant="soft" padding={1.5}>
                                <Stack spacing={0.5}>
                                    <Typography variant="body2" sx={{ fontFamily: fontMono, fontSize: fontSizes.sm }}>
                                        {picked.error
                                            ? picked.error
                                            : `${picked.user ?? ''}@${picked.host_name ?? picked.alias}:${picked.port ?? 22}`}
                                    </Typography>
                                    {picked.proxy_jump && (
                                        <Typography variant="caption" color="text.secondary">
                                            {t('remoteHosts.dialog.sshConfigJump', { jump: picked.proxy_jump })}
                                        </Typography>
                                    )}
                                    {picked.warnings?.map((warning) => (
                                        <Typography key={warning} variant="caption" color="text.secondary">{warning}</Typography>
                                    ))}
                                    <Box>
                                        <Button size="small" onClick={() => setSshConfigHost('')}>
                                            {t('remoteHosts.dialog.sshConfigManual')}
                                        </Button>
                                    </Box>
                                </Stack>
                            </Surface>

                            <Stack spacing={1.5}>
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.endpoint')} value={endpoint} onChange={(e) => setEndpoint(e.target.value)} placeholder="127.0.0.1:12580" />
                                <TextField
                                    size="small"
                                    fullWidth
                                    type="password"
                                    label={t('remoteHosts.dialog.token')}
                                    value={token}
                                    onChange={(e) => setToken(e.target.value)}
                                    required={!editing}
                                    placeholder={editing && host?.has_token ? t('remoteHosts.dialog.keepSecret') : 'tb-user-…'}
                                    helperText={t('remoteHosts.dialog.tokenHint')}
                                />
                            </Stack>

                            <Box>
                                <Button size="small" onClick={() => setAdvanced((v) => !v)}>
                                    {advanced ? t('remoteHosts.dialog.advancedLess') : t('remoteHosts.dialog.advanced')}
                                </Button>
                            </Box>
                            <Collapse in={advanced}>{advancedFields}</Collapse>
                        </>
                    ) : (
                        <>
                            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.name')} value={name} onChange={(e) => setName(e.target.value)} placeholder="dev-box" />
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.username')} value={user} onChange={(e) => setUser(e.target.value)} placeholder="alice" required />
                            </Stack>
                            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.host')} value={sshHost} onChange={(e) => setSshHost(e.target.value)} placeholder="dev-box.lan" required />
                                <TextField size="small" sx={{ width: { xs: '100%', sm: 140 } }} label={t('remoteHosts.dialog.port')} value={port} onChange={(e) => setPort(e.target.value.replace(/[^0-9]/g, ''))} />
                            </Stack>

                            <Box>
                                <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.75 }}>
                                    {t('remoteHosts.dialog.auth')}
                                </Typography>
                                <ToggleButtonGroup
                                    size="small"
                                    exclusive
                                    value={auth}
                                    onChange={(_, v: RemoteAuth | null) => v && setAuth(v)}
                                    fullWidth
                                >
                                    <ToggleButton value="agent">{t('remoteHosts.dialog.authAgent')}</ToggleButton>
                                    <ToggleButton value="key">{t('remoteHosts.dialog.authKey')}</ToggleButton>
                                    <ToggleButton value="password">{t('remoteHosts.dialog.authPassword')}</ToggleButton>
                                </ToggleButtonGroup>
                            </Box>

                            {auth === 'key' && (
                                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                                    <TextField size="small" fullWidth label={t('remoteHosts.dialog.identityFile')} value={identityFile} onChange={(e) => setIdentityFile(e.target.value)} placeholder="~/.ssh/id_ed25519" />
                                    <TextField size="small" fullWidth type="password" label={t('remoteHosts.dialog.passphrase')} value={passphrase} onChange={(e) => setPassphrase(e.target.value)} placeholder={editing && host?.has_passphrase ? t('remoteHosts.dialog.keepSecret') : ''} />
                                </Stack>
                            )}
                            {auth === 'password' && (
                                <TextField size="small" fullWidth type="password" label={t('remoteHosts.dialog.password')} value={password} onChange={(e) => setPassword(e.target.value)} placeholder={editing && host?.has_password ? t('remoteHosts.dialog.keepSecret') : ''} />
                            )}

                            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.endpoint')} value={endpoint} onChange={(e) => setEndpoint(e.target.value)} placeholder="127.0.0.1:12580" />
                                <TextField size="small" fullWidth label={t('remoteHosts.dialog.knownHosts')} value={knownHostsFile} onChange={(e) => setKnownHostsFile(e.target.value)} placeholder="~/.ssh/known_hosts" />
                            </Stack>
                            {proxyFields}
                            {teamUrlField}

                            <TextField
                                size="small"
                                fullWidth
                                type="password"
                                label={t('remoteHosts.dialog.token')}
                                value={token}
                                onChange={(e) => setToken(e.target.value)}
                                required={!editing}
                                placeholder={editing && host?.has_token ? t('remoteHosts.dialog.keepSecret') : 'tb-user-…'}
                                helperText={t('remoteHosts.dialog.tokenHint')}
                            />
                        </>
                    )}

                    {test && (
                        <Surface variant="soft" padding={1.5}>
                            <Stack spacing={0.75}>
                                <RemoteStateLabel state={test.state} size="body2" />
                                {test.fingerprint && (
                                    <Typography variant="caption" color="text.secondary" sx={{ fontFamily: fontMono, fontSize: fontSizes.sm, wordBreak: 'break-all' }}>
                                        {test.fingerprint}
                                    </Typography>
                                )}
                                {test.state === 'online' && (
                                    <Typography variant="caption" color="text.secondary">
                                        {t('remoteHosts.dialog.testOnline', {
                                            version: test.version ?? '—',
                                            count: test.project_count ?? 0,
                                        })}
                                    </Typography>
                                )}
                                {test.error && (
                                    <Typography variant="caption" color="text.secondary">
                                        {test.error}
                                    </Typography>
                                )}
                            </Stack>
                        </Surface>
                    )}

                    {error && <Alert severity="error">{error}</Alert>}
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} disabled={busy}>{t('common.cancel')}</Button>
                <Button onClick={() => void runTest()} disabled={busy}>
                    {busy ? <CircularProgress size={18} /> : t('remoteHosts.dialog.test')}
                </Button>
                {trustFingerprint ? (
                    <Button variant="contained" onClick={() => void save(trustFingerprint)} disabled={busy}>
                        {t('remoteHosts.dialog.trustAndConnect')}
                    </Button>
                ) : (
                    <Button variant="contained" onClick={() => void save()} disabled={busy}>
                        {t('remoteHosts.dialog.save')}
                    </Button>
                )}
            </DialogActions>
        </Dialog>
    );
}

// Credentials → System and Tools (.design/credentials-section.md). Built from
// the AI keys page's pieces: PageHeader + one table card per group, a SectionTitle per
// group, table-card groups, the bordered action group, the row overflow menu,
// ConfirmPopover, the token modal and Access control's rotate dialog.
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    Alert, Box, Button, Divider, IconButton, Menu, MenuItem, Paper, Stack,
    Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography,
} from '@mui/material';
import { Add, ContentCopy, MoreVert, OpenInNew, Visibility, VpnKey, Warning } from '@/components/icons';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import PageHeader from '@tingly/ui/components/PageHeader';
import Surface from '@tingly/ui/components/Surface';
import EmptyState from '@tingly/ui/components/EmptyState';
import StatusDot from '@tingly/ui/components/StatusDot';
import ConfirmPopover from '@tingly/ui/components/ConfirmPopover';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { tableCardSx, tableHeaderBarSx } from '@tingly/ui/theme/table';
import { SectionTitle } from './SectionTitle';
import { SecretValueModal } from './SecretValueModal';
import { TokenResetSuccessAlert } from './TokenResetSuccessAlert';
import { useRowOverflowMenu } from '@tingly/ui/hooks/useRowOverflowMenu';
import { useNotify } from '@/hooks/useNotify';
import { useAuth } from '@/contexts/AuthContext';
import { api } from '@/services/api';
import { listCredentials, revealCredential, rotateCredential, type Credential, type CredentialKind } from './credentialsApi';
import { remoteHostsApi } from '@/features/remoteHosts/api';
import { CredentialEditor, type EditTarget } from './CredentialEditors';
import { space } from '@tingly/ui/theme/space';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';
import ErrorState from '@tingly/ui/components/ErrorState';

const GROUPS: Record<CredentialKind, string[]> = {
    system: ['access', 'sharing', 'remote', 'signing'],
    tools: ['webtool', 'mcp', 'bot', 'github'],
};

// Fixed column widths, as on the AI keys table.
const COLUMNS = [
    { key: 'status', width: 96 },
    { key: 'name', width: 190 },
    { key: 'usedBy', width: 190 },
    { key: 'value', width: 200 },
    { key: 'lastUsed', width: 150 },
    { key: 'actions', width: 180 },
] as const;

// The web-tool key each source takes, and the tool that tests it.
const WEBTOOL: Record<string, { name: string; tool: string; backend: string }> = {
    DEEPSEEK_API_KEY: { name: 'DeepSeek', tool: 'mcp_web_search', backend: 'deepseek' },
    SERPER_API_KEY: { name: 'Serper', tool: 'mcp_web_search', backend: 'serper' },
    KEENABLE_API_KEY: { name: 'Keenable', tool: 'mcp_web_search', backend: 'keenable' },
    JINA_API_KEY: { name: 'Jina', tool: 'mcp_web_fetch', backend: 'jina' },
    FIRECRAWL_API_KEY: { name: 'Firecrawl', tool: 'mcp_web_search', backend: 'firecrawl' },
};

type TestState = { ok: boolean; message: string };

export function editTarget(row: Credential): EditTarget | null {
    switch (row.group) {
        case 'webtool': return { kind: 'webtool' };
        case 'mcp': return row.ref ? { kind: 'mcp', sourceId: row.ref } : null;
        case 'bot': return row.ref && row.platform ? { kind: 'bot', uuid: row.ref, platform: row.platform } : null;
        case 'remote': return row.ref ? { kind: 'remote', hostId: row.ref } : null;
        default: return null;
    }
}

export function homeOf(row: Credential): string | null {
    switch (row.group) {
        case 'access': return '/access-control';
        case 'sharing': return '/agent/team/keys';
        case 'remote': return row.ref ? `/remote-hosts/${encodeURIComponent(row.ref)}` : null;
        case 'mcp': return row.ref ? `/mcp/tools?source=${encodeURIComponent(row.ref)}` : null;
        case 'bot': return row.platform ? `/bots/${row.platform}` : null;
        default: return null;
    }
}

const canTest = (row: Credential) => row.group === 'webtool' || row.group === 'mcp' || row.group === 'remote';

export default function CredentialsKindPage({ kind }: { kind: CredentialKind }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const notify = useNotify();
    const { login } = useAuth();
    const [rows, setRows] = useState<Credential[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState('');
    const [tests, setTests] = useState<Record<string, TestState>>({});
    const [testing, setTesting] = useState<string | null>(null);
    const [revealAsk, setRevealAsk] = useState<{ row: Credential; anchor: HTMLElement; copy: boolean } | null>(null);
    const [revealed, setRevealed] = useState<{ row: Credential; value: string; loading: boolean } | null>(null);
    const [rotateAsk, setRotateAsk] = useState<Credential | null>(null);
    const [rotating, setRotating] = useState(false);
    const [rotated, setRotated] = useState<{ row: Credential; value: string } | null>(null);
    const [editing, setEditing] = useState<EditTarget | null>(null);
    const { menu, openMenu, closeMenu } = useRowOverflowMenu();
    const { copied: rotatedCopied, copy: copyRotated } = useCopyFeedback();
    const { copy: copyValue } = useCopyFeedback();
    const k = (key: string, opts?: Record<string, unknown>) => t(`credentialsSection.${key}`, opts ?? {});

    const load = useCallback(async () => {
        const res = await listCredentials(kind);
        if (res?.success) {
            setRows(res.data ?? []);
            setError('');
        } else {
            setError(res?.error || t('credentialsSection.loadFailed'));
        }
        setLoading(false);
    }, [kind, t]);
    // System and Tools are separate routes, so a kind change remounts the page.
    useEffect(() => { void load(); }, [load]);

    const groups = useMemo(() => GROUPS[kind]
        .map(group => ({ group, rows: rows.filter(r => r.group === group) }))
        .filter(g => g.rows.length > 0), [kind, rows]);

    // ── Display text ──
    const fieldName = (row: Credential) => {
        if (row.group === 'bot') return k(`botFields.${row.field}`, { defaultValue: row.field });
        if (row.key === 'mcp_oauth_secret') return k('names.mcp_oauth_secret');
        return row.field ?? '';
    };
    const name = (row: Credential): string => {
        switch (row.key) {
            case 'sharing_key': return row.label || k('names.sharing_key');
            case 'remote_host': return row.label || row.ref || '';
            case 'webtool_key': return WEBTOOL[row.field ?? '']?.name ?? row.field ?? '';
            case 'mcp_header': case 'mcp_env': case 'mcp_oauth_secret': case 'bot_secret':
                return `${row.label || row.platform || ''} · ${fieldName(row)}`;
            default: return k(`names.${row.key}`);
        }
    };
    const usedBy = (row: Credential): string => k(`usedBy.${row.key}`, {
        name: row.label || row.ref || '',
        platform: t(`layout.platforms.${row.platform}`, { defaultValue: row.platform ?? '' }),
    });
    const statusOf = (row: Credential): string => {
        const test = tests[row.id];
        if (test && !test.ok) return 'invalid';
        return row.status;
    };
    const valueText = (row: Credential): { text: string; mono: boolean } => {
        if (row.status === 'unset') return { text: k('value.unset'), mono: false };
        if (row.flags?.length) return { text: k('value.flags', { flags: row.flags.map(f => k(`flags.${f}`)).join(', ') }), mono: false };
        if (row.hint) return { text: row.hint, mono: true };
        if (row.group === 'github') return { text: k('value.github'), mono: false };
        if (row.group === 'signing') return { text: k('value.hidden'), mono: false };
        return { text: k('value.set'), mono: false };
    };
    const lastText = (row: Credential): string => {
        const test = tests[row.id];
        if (test) return test.message;
        if (row.last_used_at) return k('lastUsedAt', { when: new Date(row.last_used_at).toLocaleString() });
        return '—';
    };

    // ── Actions ──
    const doReveal = async (row: Credential, copy: boolean) => {
        if (!copy) setRevealed({ row, value: '', loading: true });
        const res = await revealCredential(row.id);
        if (!res?.success || !res.value) {
            setRevealed(null);
            notify.error(res?.error || k('revealFailed'));
            return;
        }
        if (copy) { void copyValue(res.value, () => notify.success(k('copied')), () => notify.error(k('copyFailed'))); return; }
        setRevealed({ row, value: res.value, loading: false });
    };

    const doRotate = async () => {
        const row = rotateAsk;
        if (!row) return;
        setRotating(true);
        const res = await rotateCredential(row.id);
        setRotating(false);
        setRotateAsk(null);
        if (!res?.success || !res.value) {
            notify.error(res?.error || k('rotateFailed'));
            return;
        }
        if (row.key === 'user_token') await login(res.value);
        setRotated({ row, value: res.value });
        void load();
    };

    const doTest = async (row: Credential) => {
        setTesting(row.id);
        let result: TestState;
        try {
            if (row.group === 'webtool') {
                const w = WEBTOOL[row.field ?? ''];
                const res = await api.testWebTool({ tool: w?.tool ?? 'mcp_web_search', backend: w?.backend });
                result = res?.success ? { ok: true, message: k('test.ok', { ms: res.elapsed_ms ?? 0 }) } : { ok: false, message: k('test.failed', { error: res?.error || '' }) };
            } else if (row.group === 'mcp') {
                const res = await api.checkMCPSource(row.ref ?? '');
                result = res?.success ? { ok: true, message: k('test.connected') } : { ok: false, message: k('test.failed', { error: res?.error || '' }) };
            } else {
                const res = await remoteHostsApi.testExisting(row.ref ?? '');
                result = res?.state === 'online'
                    ? { ok: true, message: k('test.connected') }
                    : { ok: false, message: k('test.failed', { error: res?.error || res?.state || '' }) };
            }
        } catch (e) {
            result = { ok: false, message: k('test.failed', { error: e instanceof Error ? e.message : '' }) };
        }
        setTesting(null);
        setTests(prev => ({ ...prev, [row.id]: result }));
    };

    const menuRow = rows.find(r => r.id === menu.rowId);
    const textButtonSx = { fontSize: fontSizes.sm, minWidth: 'auto', px: { xs: 0.75, xl: 1 } };

    const renderRow = (row: Credential) => {
        const st = statusOf(row);
        const value = valueText(row);
        const target = editTarget(row);
        const buttons: React.ReactNode[] = [];
        if (row.rotatable) {
            buttons.push(<Button key="rotate" variant="text" size="small" color="inherit" onClick={() => setRotateAsk(row)} sx={textButtonSx}>{k('actions.rotate')}</Button>);
        } else if (target) {
            buttons.push(<Button key="edit" variant="text" size="small" color="inherit" aria-label={`${k('actions.edit')} ${name(row)}`} onClick={() => setEditing(target)} sx={textButtonSx}>{row.status === 'unset' ? k('actions.set') : k('actions.edit')}</Button>);
        }
        if (canTest(row)) {
            buttons.push(<Button key="test" variant="text" size="small" color="inherit" disabled={row.status === 'unset' || testing === row.id} onClick={() => void doTest(row)} sx={textButtonSx}>{testing === row.id ? k('actions.testing') : k('actions.test')}</Button>);
        }
        const hasMenu = row.revealable || Boolean(homeOf(row));
        return (
            <TableRow key={row.id} hover>
                <TableCell>
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                        <StatusDot tone={st === 'set' ? 'success' : st === 'invalid' ? 'error' : 'muted'} size={8} />
                        <Typography variant="body2">{k(`status.${st}`)}</Typography>
                    </Stack>
                </TableCell>
                <TableCell>
                    <Tooltip arrow placement="top" title={row.storage}>
                        <Typography variant="body2" sx={{ fontWeight: 500, wordBreak: 'break-word' }}>{name(row)}</Typography>
                    </Tooltip>
                </TableCell>
                <TableCell>
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>{usedBy(row)}</Typography>
                </TableCell>
                <TableCell>
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                        {row.revealable && (
                            <Tooltip title={k('actions.reveal')}>
                                <IconButton size="small" sx={{ p: iconButtonPadding.inline }} aria-label={`${k('actions.reveal')} ${name(row)}`} onClick={e => setRevealAsk({ row, anchor: e.currentTarget, copy: false })}>
                                    <Visibility fontSize="small" />
                                </IconButton>
                            </Tooltip>
                        )}
                        <Typography variant="body2" sx={{ fontFamily: value.mono ? fontMono : undefined, wordBreak: 'break-all', color: value.mono ? 'text.primary' : 'text.secondary' }}>
                            {value.text}
                        </Typography>
                    </Stack>
                </TableCell>
                <TableCell>
                    <Typography variant="body2" sx={{ color: 'text.secondary', wordBreak: 'break-word' }}>{lastText(row)}</Typography>
                </TableCell>
                <TableCell>
                    {(buttons.length > 0 || hasMenu) && (
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, border: 1, borderColor: 'divider', borderRadius: radius.card, p: 0.5, width: 'fit-content' }}>
                            {buttons.flatMap((b, i) => i === 0 ? [b] : [<Divider key={`d${i}`} orientation="vertical" flexItem />, b])}
                            {hasMenu && buttons.length > 0 && <Divider orientation="vertical" flexItem />}
                            {hasMenu && (
                                <IconButton size="small" aria-label={k('actions.more', { name: name(row) })} onClick={e => openMenu(e, row.id)}>
                                    <MoreVert fontSize="small" />
                                </IconButton>
                            )}
                        </Box>
                    )}
                </TableCell>
            </TableRow>
        );
    };

    const isTools = kind === 'tools';
    const count = rows.length;
    return (
        <PageLayout loading={loading}>
            <Stack spacing={space.stack}>
                <PageHeader
                    title={k(`${kind}.title`)}
                    subtitle={count === 0 ? k(`${kind}.subtitle`) : `${k(`${kind}.subtitle`)} · ${k('count', { count })}`}
                />
                {error && <ErrorState onRetry={() => void load()}>{error}</ErrorState>}
                {rotated && (
                    <TokenResetSuccessAlert
                        title={k('rotated.title', { name: name(rotated.row) })}
                        message={k('rotated.message')}
                        token={rotated.value}
                        copiedTooltip={rotatedCopied}
                        onCopy={() => copyRotated(rotated.value)}
                        copyLabel={k('actions.copy')}
                        copiedLabel={k('copied')}
                        acknowledgeLabel={k('rotated.saved')}
                        onAcknowledge={() => setRotated(null)}
                    />
                )}
                {count === 0 && !error ? (
                    <Surface padding={space.card}>
                        <EmptyState
                            icon={<VpnKey />}
                            title={k(`${kind}.emptyTitle`)}
                            description={k(`${kind}.emptyDescription`)}
                            primaryAction={isTools ? { label: k('tools.setUpWebSearch'), icon: <Add />, onClick: () => setEditing({ kind: 'webtool' }) } : undefined}
                            secondaryAction={isTools ? { label: k('tools.connectBot'), onClick: () => navigate('/bots/overview') } : undefined}
                        />
                    </Surface>
                ) : (
                    <Stack spacing={2}>
                        {groups.map(g => (
                            <Paper key={g.group} elevation={0} sx={tableCardSx}>
                                <Box sx={tableHeaderBarSx}>
                                    <SectionTitle label={k(`groups.${g.group}`)} count={g.rows.length} />
                                </Box>
                                <TableContainer sx={{ overflowX: 'auto' }}>
                                    <Table sx={{ tableLayout: 'fixed', width: '100%', minWidth: COLUMNS.reduce((s, c) => s + c.width, 0) }}>
                                        <TableHead>
                                            <TableRow>{COLUMNS.map(c => <TableCell key={c.key} sx={{ width: c.width }}>{k(`columns.${c.key}`)}</TableCell>)}</TableRow>
                                        </TableHead>
                                        <TableBody>{g.rows.map(renderRow)}</TableBody>
                                    </Table>
                                </TableContainer>
                            </Paper>
                        ))}
                    </Stack>
                )}
            </Stack>

            {/* Overflow menu: as on the AI keys table */}
            <Menu
                anchorEl={menu.anchorEl}
                open={Boolean(menu.anchorEl)}
                onClose={closeMenu}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                {menuRow && [
                    menuRow.revealable && (
                        <MenuItem key="reveal" onClick={() => { const anchor = menu.anchorEl!; closeMenu(); setRevealAsk({ row: menuRow, anchor, copy: false }); }}>
                            <Visibility fontSize="small" sx={{ mr: 1 }} /> {k('actions.reveal')}
                        </MenuItem>
                    ),
                    menuRow.revealable && (
                        <MenuItem key="copy" onClick={() => { const anchor = menu.anchorEl!; closeMenu(); setRevealAsk({ row: menuRow, anchor, copy: true }); }}>
                            <ContentCopy fontSize="small" sx={{ mr: 1 }} /> {k('actions.copy')}
                        </MenuItem>
                    ),
                    homeOf(menuRow) && (
                        <MenuItem key="open" onClick={() => { closeMenu(); navigate(homeOf(menuRow)!); }}>
                            <OpenInNew fontSize="small" sx={{ mr: 1 }} /> {k(`openIn.${menuRow.group}`)}
                        </MenuItem>
                    ),
                ].filter(Boolean)}
            </Menu>

            {/* Reveal and copy both send the value to the browser: ask first. */}
            <ConfirmPopover
                anchorEl={revealAsk?.anchor ?? null}
                title={revealAsk ? k(revealAsk.copy ? 'revealConfirm.copyTitle' : 'revealConfirm.title', { name: name(revealAsk.row) }) : ''}
                description={k('revealConfirm.description')}
                confirmLabel={revealAsk?.copy ? k('actions.copy') : k('actions.reveal')}
                cancelLabel={k('cancel')}
                onClose={() => setRevealAsk(null)}
                onConfirm={() => { const ask = revealAsk!; setRevealAsk(null); void doReveal(ask.row, ask.copy); }}
            />

            <SecretValueModal
                open={Boolean(revealed)}
                title={revealed ? name(revealed.row) : ''}
                value={revealed?.value ?? ''}
                loading={revealed?.loading}
                loadingLabel={k('revealing')}
                note={k('revealedNote')}
                copyLabel={k('actions.copy')}
                copiedLabel={k('copied')}
                closeLabel={k('close')}
                onClose={() => setRevealed(null)}
            />

            {/* Rotate: Access control's confirm dialog */}
            <ConfirmDialog
                open={Boolean(rotateAsk)}
                onClose={() => setRotateAsk(null)}
                onConfirm={() => void doRotate()}
                loading={rotating}
                confirmColor="warning"
                confirmLabel={k('actions.rotate')}
                confirmingLabel={k('rotating')}
                cancelLabel={k('cancel')}
                title={
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <Warning color="warning" />
                        <Typography variant="h6">{rotateAsk ? k('rotateConfirm.title', { name: name(rotateAsk) }) : ''}</Typography>
                    </Box>
                }
                description={rotateAsk && (
                    <>
                        <Typography variant="body1" gutterBottom>{k('rotateConfirm.body')}</Typography>
                        <Stack sx={{ mt: 2 }} spacing={1}>
                            <Typography variant="body2" sx={{ color: 'text.secondary' }}>• {k('rotateConfirm.usedBy', { usedBy: usedBy(rotateAsk) })}</Typography>
                            <Typography variant="body2" sx={{ color: 'text.secondary' }}>• {k('rotateConfirm.stops')}</Typography>
                            {rotateAsk.key === 'user_token' && (
                                <Typography variant="body2" sx={{ color: 'text.secondary' }}>• {k('rotateConfirm.userToken')}</Typography>
                            )}
                        </Stack>
                        <Alert severity="warning" sx={{ mt: 2 }}>{k('rotateConfirm.audit')}</Alert>
                    </>
                )}
            />

            <CredentialEditor target={editing} onClose={() => setEditing(null)} onSaved={() => { setTests({}); void load(); }} />
        </PageLayout>
    );
}

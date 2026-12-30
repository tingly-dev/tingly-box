import { useAutoRefresh } from '@/hooks/useAutoRefresh';
import CardGrid from '@tingly/ui/components/CardGrid';
import { displayVersion } from '@/utils/version';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import SectionCard from '@tingly/ui/components/SectionCard';
import { Logout, Refresh as RefreshIcon, CheckCircle as IconCircleCheck, Cancel as IconCircleX, Info as IconInfoCircle, Lock as IconLock, License as IconLicense, GitHub as IconBrandGithub, Translate as IconLanguage, Brush as IconBrush, Computer as IconInterface, Check as IconCheck, AccessTime as IconClock, Router as IconRouter, tablerMui } from '@/components/icons';
import { IconPalette } from '@tabler/icons-react';
import { UpdatePanelDialog } from '@/components/UpdatePanelDialog';
import { CopyIconButton } from '@tingly/ui/components/CopyIconButton';
import Tag from '@tingly/ui/components/Tag';
import { Box, Button, Grid, CircularProgress, Divider, IconButton, InputAdornment, Link, Stack, Switch, TextField, Tooltip, Typography } from '@mui/material';
import { useTheme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useHealth } from '@/contexts/HealthContext';
import { useVersion } from '@/contexts/VersionContext';
import { useAuth } from '@/contexts/AuthContext';
import { useThemeMode } from '@/contexts/ThemeContext';
import { useNotify } from '@/hooks/useNotify';
import { api } from '@/services/api';
import { getThemeOptions } from '@tingly/ui/theme/options';
import { SUPPORTED_LANGUAGES, resolveLanguage } from '@/i18n';
import { setShellPref, shellChoices, shownChoice, useUiShell } from '@/shell/uiShell';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';

const IconPaletteMui = tablerMui(IconPalette);

// Label column width shared by every settings row — keeps the value column
// (the actual visual anchor) vertically aligned across cards.
const LABEL_WIDTH = 140;

// Cards span the full page width (consistent with every other page); only the
// *content* inside each card is capped (via the Box maxWidth in each SectionCard) so
// settings rows and inputs don't stretch uncomfortably wide on big screens.
const CONTENT_MAX_WIDTH = 720;

/**
 * SettingsRow — the shared label-column rhythm for this page.
 * `[icon + label (fixed)]  [children (flex)]  [optional trailing action]`
 * Replaces ~7 hand-rolled Box rows that had drifted on gap / icon size / wrapper.
 */
const SettingsRow = ({
    icon,
    label,
    children,
    action,
}: {
    icon: ReactNode;
    label: string;
    children: ReactNode;
    action?: ReactNode;
}) => (
    <Box sx={{ display: 'flex', alignItems: 'center', py: 0.5, gap: 3 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: LABEL_WIDTH, color: 'text.secondary' }}>
            {icon}
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                {label}
            </Typography>
        </Box>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flex: 1, minWidth: 0 }}>
            {children}
        </Box>
        {action}
    </Box>
);

/**
 * ThemePalettePreview — swatches for the *currently active* theme, so
 * choosing a theme in the chip row above shows what it actually looks like
 * instead of just a name + a tiny icon. Reads live off `useTheme()` (the
 * MUI theme created for `themeMode`), so it always reflects the real
 * palette values — no hand-copied hex codes to keep in sync.
 *
 * Includes both base colors (primary/secondary/paper) and the two state
 * layers (hover/selected) that are easy to get "technically applied but
 * invisible" — e.g. an action.hover alpha too low to notice in practice.
 */
const ThemePalettePreview = () => {
    const theme = useTheme();
    const swatchSx = {
        width: 30,
        height: 30,
        borderRadius: radius.row,
        border: '1px solid',
        borderColor: 'divider',
        flexShrink: 0,
    } as const;

    const colorSwatches: { label: string; color: string }[] = [
        { label: 'primary.main', color: theme.palette.primary.main },
        { label: 'primary.light', color: theme.palette.primary.light },
        { label: 'primary.dark', color: theme.palette.primary.dark },
        { label: 'secondary.main', color: theme.palette.secondary.main },
        { label: 'secondary.light', color: theme.palette.secondary.light },
        { label: 'background.paper', color: theme.palette.background.paper as string },
    ];

    return (
        <Stack direction="row" spacing={0.75} sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
            {colorSwatches.map(({ label, color }) => (
                <Tooltip key={label} title={`${label} · ${color}`} arrow placement="top">
                    <Box sx={{ ...swatchSx, bgcolor: color }} />
                </Tooltip>
            ))}
            <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />
            <Tooltip title={`action.hover · ${theme.palette.action.hover}`} arrow placement="top">
                <Box sx={{ ...swatchSx, bgcolor: 'action.hover' }} />
            </Tooltip>
            <Tooltip title={`action.selected · ${theme.palette.action.selected}`} arrow placement="top">
                <Box sx={{ ...swatchSx, bgcolor: 'action.selected' }} />
            </Tooltip>
        </Stack>
    );
};

const System = () => {
    const { t, i18n } = useTranslation();
    const { currentVersion, latestVersion, hasUpdate, showUpdateDialog, openUpdateDialog, closeUpdateDialog } = useVersion();
    const { isHealthy, checking, checkHealth } = useHealth();
    const { logout: authLogout } = useAuth();
    const { mode: themeMode, setTheme } = useThemeMode();
    const { pref: shellPref } = useUiShell();
    const themeOptions = useMemo(() => getThemeOptions(t), [t]);
    const notify = useNotify();
    const [serverStatus, setServerStatus] = useState<any>(null);
    const [loading, setLoading] = useState(true);
    const [respectEnvProxy, setRespectEnvProxy] = useState<boolean | null>(null);
    const [globalProxyUrl, setGlobalProxyUrl] = useState('');
    const [globalProxyInput, setGlobalProxyInput] = useState('');
    const [proxyUrlSaving, setProxyUrlSaving] = useState(false);
    const isServerStatusAvailable = Boolean(serverStatus);
    const serverStatusLabel = !isServerStatusAvailable
        ? t('system.status.unavailable')
        : serverStatus.server_running ? t('system.status.running') : t('system.status.stopped');

    const handleForceLogout = () => {
        authLogout();
        notify.info('Logged out successfully');
        setTimeout(() => {
            window.location.href = '/login';
        }, 500);
    };

    const changeLanguage = async (lng: string) => {
        await i18n.changeLanguage(lng);
        // Save language preference to localStorage
        localStorage.setItem('i18nextLng', lng);
        notify.success(i18n.getFixedT(lng)('system.language.saveSuccess'));
    };

    const shownVersion = displayVersion(currentVersion);

    const saveGlobalProxyUrl = async () => {
        setProxyUrlSaving(true);
        const result = await api.updateConfig({
            http_transport: { global_proxy_url: globalProxyInput },
        });
        if (result.success) {
            setGlobalProxyUrl(globalProxyInput);
            notify.success(t('system.proxy.globalProxyUrl.saveSuccess'));
        } else {
            notify.error(t('system.proxy.globalProxyUrl.saveFailed'));
        }
        setProxyUrlSaving(false);
    };

    const loadServerStatus = useCallback(async () => {
        const result = await api.getStatus();
        if (result.success) {
            setServerStatus(result.data);
        }
    }, []);

    useEffect(() => {
        const loadProxyConfig = async () => {
            const result = await api.getConfig();
            if (result.success && result.data) {
                const value = result.data.http_transport?.respect_env_proxy;
                setRespectEnvProxy(value === null ? false : value);
                const gpUrl = result.data.http_transport?.global_proxy_url ?? '';
                setGlobalProxyUrl(gpUrl);
                setGlobalProxyInput(gpUrl);
            }
        };

        void Promise.allSettled([loadServerStatus(), loadProxyConfig()])
            .then(() => setLoading(false));
    }, [loadServerStatus]);

    useAutoRefresh(!loading, loadServerStatus, { intervalMs: 30_000 });

    const toggleProxy = () => {
        const newValue = !respectEnvProxy;
        setRespectEnvProxy(newValue);

        api.updateConfig({
            http_transport: {
                respect_env_proxy: newValue,
            },
        }).then((result) => {
            if (!result.success) {
                setRespectEnvProxy(!newValue);
            }
        });
    };

    return (
        <PageLayout loading={loading}>
            <CardGrid>
                {/* Server Status — "Is the gateway healthy?" Actions sit on
                    the Server row itself (trailing icons), matching how the
                    About card keeps its copy button on the Version row. */}
                <Grid size={12}>
                    <SectionCard title={t('system.serverStatus.title')} titleComponent="h1" padded>
                    <Box sx={{ maxWidth: CONTENT_MAX_WIDTH }}>
                        <Stack spacing={1.5}>
                            <SettingsRow
                                icon={
                                    serverStatus?.server_running ? (
                                        <IconCircleCheck sx={{ fontSize: iconSize.sm, color: 'success.main' }} />
                                    ) : (
                                        <IconCircleX sx={{ fontSize: iconSize.sm, color: isServerStatusAvailable ? 'error.main' : 'text.secondary' }} />
                                    )
                                }
                                label={t('system.serverStatus.server')}
                                action={
                                    <Stack direction="row" spacing={0.5}>
                                        <Tooltip title={t('system.serverStatus.forceLogout')} arrow>
                                            <IconButton
                                                onClick={handleForceLogout}
                                                size="small"
                                                aria-label={t('system.serverStatus.forceLogout')}
                                            >
                                                <Logout sx={{ fontSize: iconSize.sm }} />
                                            </IconButton>
                                        </Tooltip>
                                        <Tooltip title={t('system.serverStatus.refreshStatus')} arrow>
                                            <IconButton
                                                onClick={() => { loadServerStatus(); checkHealth(); }}
                                                size="small"
                                                aria-label={t('system.serverStatus.refreshStatus')}
                                            >
                                                {checking ? <CircularProgress size={16} /> : <RefreshIcon sx={{ fontSize: iconSize.sm }} />}
                                            </IconButton>
                                        </Tooltip>
                                    </Stack>
                                }
                            >
                                <Typography variant="body2" sx={{ color: 'text.primary' }}>
                                    {serverStatusLabel}
                                    {isHealthy && (
                                        <Typography component="span" variant="body2" sx={{ color: 'success.main', ml: 1 }}>
                                            · {t('system.status.connected')}
                                        </Typography>
                                    )}
                                </Typography>
                            </SettingsRow>
                            {serverStatus?.uptime && (
                                <SettingsRow icon={<IconClock sx={{ fontSize: iconSize.sm }} />} label={t('system.status.uptime')}>
                                    <Typography variant="body2" sx={{ color: 'text.primary' }}>
                                        {serverStatus.uptime}
                                    </Typography>
                                </SettingsRow>
                            )}
                            <SettingsRow
                                icon={<IconInfoCircle sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />}
                                label={t('system.about.version')}
                                action={
                                    <CopyIconButton
                                        value={shownVersion}
                                        label={t('system.about.copyVersion')}
                                        copiedLabel={t('common.copied')}
                                        iconSize={16}
                                        tooltipPlacement="top"
                                        tooltipArrow
                                        onCopied={() => notify.success(t('system.about.versionCopied'))}
                                    />
                                }
                            >
                                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
                                    <Tooltip
                                        title={hasUpdate && latestVersion ? t('system.about.updateAvailable', { version: displayVersion(latestVersion) }) : t('system.about.checkUpdate')}
                                        placement="top"
                                        arrow
                                    >
                                        <Typography
                                            component="span"
                                            variant="body2"
                                            onClick={showUpdateDialog}
                                            sx={{
                                                color: 'text.primary',
                                                cursor: 'pointer',
                                                transition: transition('color'),
                                                '&:hover': { color: 'primary.main' },
                                            }}
                                        >
                                            {shownVersion}
                                        </Typography>
                                    </Tooltip>
                                    {hasUpdate && latestVersion && (
                                        <Typography
                                            component="span"
                                            variant="caption"
                                            onClick={showUpdateDialog}
                                            sx={{
                                                color: 'warning.main',
                                                cursor: 'pointer',
                                                '&:hover': { textDecoration: 'underline' },
                                            }}
                                        >
                                            {t('system.about.available')} → {displayVersion(latestVersion)}
                                        </Typography>
                                    )}
                                </Box>
                            </SettingsRow>
                        </Stack>
                    </Box>
                    </SectionCard>
                </Grid>


                {/* Preferences — "How do I want the UI to behave?" */}
                <Grid size={12}>
                    <SectionCard title={t('system.preferences.title')} padded>
                    <Box sx={{ maxWidth: CONTENT_MAX_WIDTH }}>
                        <Stack spacing={1.5}>
                            <SettingsRow icon={<IconLanguage sx={{ fontSize: iconSize.sm }} />} label={t('system.language.title')}>
                                {SUPPORTED_LANGUAGES.map(({ code, labelKey }) => (
                                    <Tag
                                        key={code}
                                        label={t(labelKey)}
                                        onClick={() => changeLanguage(code)} size="lg" tone={resolveLanguage(i18n.language) === code ? 'primary' : 'neutral'} look={resolveLanguage(i18n.language) === code ? 'soft' : 'outline'}
                                    />
                                ))}
                            </SettingsRow>

                            <SettingsRow icon={<IconBrush sx={{ fontSize: iconSize.sm }} />} label={t('common.theme')}>
                                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                                    {themeOptions.map(({ value, label, renderIcon }) => (
                                        <Tag
                                            key={value}
                                            icon={renderIcon({ size: 14 })}
                                            label={label}
                                            onClick={() => setTheme(value)} size="lg" tone={themeMode === value ? 'primary' : 'neutral'} look={themeMode === value ? 'soft' : 'outline'}
                                        />
                                    ))}
                                </Box>
                            </SettingsRow>
                            <SettingsRow icon={<IconInterface sx={{ fontSize: iconSize.sm }} />} label={t('mobile.shell.title')}>
                                <Box>
                                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                                        {shellChoices().map((choice) => (
                                            <Tag
                                                key={choice}
                                                label={t(`mobile.shell.${choice}`)}
                                                onClick={() => setShellPref(choice)} size="lg" tone={shownChoice(shellPref) === choice ? 'primary' : 'neutral'} look={shownChoice(shellPref) === choice ? 'soft' : 'outline'}
                                            />
                                        ))}
                                    </Box>
                                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.75 }}>{t('mobile.shell.hint')}</Typography>
                                </Box>
                            </SettingsRow>
                            <SettingsRow icon={<IconPaletteMui sx={{ fontSize: 16 }} />} label={t('system.preferences.themePalette')}>
                                <ThemePalettePreview />
                            </SettingsRow>
                        </Stack>
                    </Box>
                    </SectionCard>
                </Grid>

                {/* Proxy — "How does TB reach upstream?" Env-proxy policy +
                    reusable URL preset, kept on their own card. */}
                <Grid size={12}>
                    <SectionCard title={t('system.proxy.title')} padded>
                    <Box sx={{ maxWidth: CONTENT_MAX_WIDTH }}>
                        <Stack spacing={2}>
                            {/* Env-proxy policy — an honest switch, not a flip-chip.
                                The off-state is just "off" (no `common.direct`
                                reuse, which collided with the network "direct"). */}
                            <Box>
                                <SettingsRow icon={<IconRouter sx={{ fontSize: iconSize.sm }} />} label={t('system.proxy.respectEnvProxy.label')}>
                                    {respectEnvProxy !== null && (
                                        <Box sx={{ display: 'flex', justifyContent: 'flex-end', width: '100%' }}>
                                            <Switch
                                                checked={respectEnvProxy}
                                                onChange={toggleProxy}
                                                size="small"
                                            />
                                        </Box>
                                    )}
                                </SettingsRow>
                                <Typography variant="caption" sx={{ color: 'text.secondary', display: 'block' }}>
                                    {t('system.proxy.respectEnvProxy.helper')}
                                </Typography>
                            </Box>

                            <Divider />

                            {/* Reusable proxy URL preset — description on its own
                                line, then the input + Save below. */}
                            <Box>
                                <SettingsRow icon={<IconLock sx={{ fontSize: iconSize.sm }} />} label={t('system.proxy.globalProxyUrl.label')}>
                                    {null}
                                </SettingsRow>
                                <Typography variant="caption" sx={{ color: 'text.secondary', display: 'block', mb: 1 }}>
                                    {t('system.proxy.globalProxyUrl.helper')}
                                </Typography>
                                <Stack direction="row" spacing={1} sx={{ alignItems: 'center', width: '100%' }}>
                                    <TextField
                                        size="small"
                                        fullWidth
                                        value={globalProxyInput}
                                        onChange={(e) => setGlobalProxyInput(e.target.value)}
                                        placeholder="http://127.0.0.1:7890"
                                        slotProps={{
                                            input: globalProxyUrl && globalProxyInput === globalProxyUrl ? {
                                                endAdornment: (
                                                    <InputAdornment position="end">
                                                        <Tooltip title={t('common.saved', { defaultValue: 'Saved' })} arrow>
                                                            <IconCheck sx={{ fontSize: iconSize.sm, color: 'success.main' }} />
                                                        </Tooltip>
                                                    </InputAdornment>
                                                )
                                            } : undefined
                                        }}
                                    />
                                    <Button
                                        size="small"
                                        variant="contained"
                                        onClick={saveGlobalProxyUrl}
                                        disabled={proxyUrlSaving || globalProxyInput === globalProxyUrl}
                                        sx={{ whiteSpace: 'nowrap', minWidth: 72 }}
                                    >
                                        {proxyUrlSaving ? <CircularProgress size={14} color="inherit" /> : t('common.save')}
                                    </Button>
                                </Stack>
                            </Box>
                        </Stack>
                    </Box>
                    </SectionCard>
                </Grid>

                {/* About — "What is this?" */}
                <Grid size={12}>
                    <SectionCard title={t('system.about.title')} padded>
                    <Box sx={{ maxWidth: CONTENT_MAX_WIDTH }}>
                        <Stack spacing={1.5}>
                            <SettingsRow icon={<IconLicense sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />} label={t('system.about.license')}>
                                <Typography variant="body2" sx={{ color: 'text.primary' }}>
                                    MPL-2.0 + Commercial
                                </Typography>
                            </SettingsRow>

                            <SettingsRow icon={<IconBrandGithub sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />} label={t('system.about.github')}>
                                <Link
                                    href="https://github.com/tingly-dev/tingly-box"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    sx={{ typography: 'body2', color: 'primary.main', textDecoration: 'none', '&:hover': { textDecoration: 'underline' } }}
                                >
                                    tingly-dev/tingly-box
                                </Link>
                            </SettingsRow>
                        </Stack>
                    </Box>
                    </SectionCard>
                </Grid>

            </CardGrid>
            {/* Update Panel Dialog */}
            <UpdatePanelDialog
                open={openUpdateDialog}
                onClose={closeUpdateDialog}
            />
        </PageLayout>
    );
};

export default System;

import { useState } from 'react';
import { Alert, Box, Button, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { ChoiceToggle } from '@/components/ChoiceToggle';
import { api } from '@/services/api';
import {
    PROXY_MODES,
    draftProxy,
    proxyError,
    proxyRequest,
    type ProxyMode,
    type WebToolDraft,
    type WebToolSetup,
} from './webToolUtils';

export interface WebToolProxyFieldProps {
    setup: WebToolSetup;
    draft: WebToolDraft;
    onDraftChange: (draft: WebToolDraft) => void;
    disabled?: boolean;
}

/**
 * The proxy web-tool requests leave through: None / Quick proxy (System) /
 * Custom, plus Test connection, which fetches a known URL through the
 * (possibly unsaved) choice with the same transport the tools use.
 */
export default function WebToolProxyField({ setup, draft, onDraftChange, disabled }: WebToolProxyFieldProps) {
    const { t } = useTranslation();
    const proxy = draftProxy(setup, draft);
    const error = proxyError(setup, draft);
    const globalUrl = setup.proxy?.global_url ?? '';
    const [testing, setTesting] = useState(false);
    const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);
    const set = (patch: WebToolDraft['proxy']) => {
        setResult(null);
        onDraftChange({ ...draft, proxy: { ...draft.proxy, ...patch } });
    };

    const runTest = async () => {
        setTesting(true);
        setResult(null);
        const res = await api.testWebToolProxy({ proxy: proxyRequest(setup, draft) });
        setTesting(false);
        const via = res?.via || t('webToolRows.proxy.direct');
        setResult(res?.success
            ? { ok: true, text: t('webToolRows.proxy.testOk', { url: res.url, via, ms: res.elapsed_ms ?? 0, status: res.status_code ?? 0 }) }
            : { ok: false, text: t('webToolRows.proxy.testFailed', { via, error: res?.error || '' }) });
    };

    const errorText = error ? t(`webToolRows.proxy.error.${error}`) : undefined;
    return (
        <Box data-testid="webtool-proxy" sx={{ mt: 1.5, pt: 1.25, borderTop: 1, borderColor: 'divider' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25, flexWrap: 'wrap' }}>
                <Typography variant="body2" sx={{ width: 84 }}>{t('webToolRows.proxy.label')}</Typography>
                <ChoiceToggle<ProxyMode>
                    flush
                    optionWidth={104}
                    value={proxy.mode}
                    ariaLabel={t('webToolRows.proxy.label')}
                    onChange={(mode) => !disabled && set({ mode })}
                    options={PROXY_MODES.map((mode) => ({ value: mode, label: t(`webToolRows.proxy.mode.${mode}`) }))}
                />
                <Button
                    size="small"
                    sx={{ ml: 'auto' }}
                    disabled={disabled || testing || !!error}
                    onClick={() => void runTest()}
                >
                    {testing ? '…' : t('webToolRows.proxy.test')}
                </Button>
            </Box>
            <Box sx={{ pl: { sm: 'calc(84px + 10px)' }, mt: 1 }}>
                {proxy.mode === 'none' && (
                    <Typography variant="caption" color="text.secondary">{t('webToolRows.proxy.noneHint')}</Typography>
                )}
                {proxy.mode !== 'none' && (
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: 'minmax(220px, 3fr) minmax(160px, 2fr)' }, gap: 1.25, alignItems: 'start' }}>
                        {proxy.mode === 'custom' ? (
                            <TextField
                                size="small"
                                autoComplete="off"
                                value={proxy.url}
                                disabled={disabled}
                                placeholder="http://127.0.0.1:7890"
                                error={error === 'url_required' || error === 'url_invalid'}
                                helperText={error === 'url_required' || error === 'url_invalid' ? errorText : t('webToolRows.proxy.urlHint')}
                                onChange={(e) => set({ url: e.target.value })}
                                slotProps={{ htmlInput: { 'aria-label': t('webToolRows.proxy.url') } }}
                            />
                        ) : globalUrl ? (
                            // Show the concrete URL the tools will use, not just "quick proxy".
                            <Typography variant="caption" color="text.secondary" sx={{ pt: 1 }} data-testid="webtool-proxy-global">
                                {t('webToolRows.proxy.globalHint', { url: globalUrl })}
                            </Typography>
                        ) : (
                            <Alert severity="warning" sx={{ py: 0 }}>{t('webToolRows.proxy.globalUnset')}</Alert>
                        )}
                        <TextField
                            size="small"
                            autoComplete="off"
                            value={proxy.no_proxy}
                            disabled={disabled}
                            placeholder="localhost, .corp.example"
                            error={error === 'no_proxy_invalid'}
                            helperText={error === 'no_proxy_invalid' ? errorText : t('webToolRows.proxy.noProxyHint')}
                            onChange={(e) => set({ no_proxy: e.target.value })}
                            slotProps={{ htmlInput: { 'aria-label': t('webToolRows.proxy.noProxy') } }}
                        />
                    </Box>
                )}
                {result && (
                    <Typography
                        variant="caption"
                        color={result.ok ? 'success.main' : 'error.main'}
                        sx={{ display: 'block', mt: 0.5 }}
                        data-testid="webtool-proxy-result"
                    >
                        {result.ok ? '✓ ' : '✗ '}{result.text}
                    </Typography>
                )}
            </Box>
        </Box>
    );
}

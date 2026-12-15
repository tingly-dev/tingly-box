import { Box, DialogActions, DialogContent, Typography } from '@mui/material';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { ConfigModalShell, QuickApplyActions } from './config/ConfigModalShell';
import { ManualFileSection } from './config/ManualFileSection';
import { useDebouncedPreview } from './config/useDebouncedPreview';
import { api } from '@/services/api';
import { radius } from '@tingly/ui/theme/radius';

interface AmpConfigModalProps {
    open: boolean;
    onClose: () => void;
    copyToClipboard: (text: string, label: string) => Promise<void>;
    showNotification?: (message: string, severity: 'success' | 'error' | 'info' | 'warning') => void;
}

type MainTab = 'quick' | 'manual';

const AMP_SETTINGS_PATH = '~/.config/amp/settings.json';
const AMP_SECRETS_PATH = '~/.local/share/amp/secrets.json';

// Amp's amp.url override: the CLI talks to this gateway locally, Tingly Box
// serves /api/provider/... under the amp scenario and proxies account/thread
// calls to ampcode.com with the Amp API key. See .design/amp.md.
const AmpConfigModal: React.FC<AmpConfigModalProps> = ({
    open,
    onClose,
    copyToClipboard,
    showNotification,
}) => {
    const { t } = useTranslation();
    const [mainTab, setMainTab] = React.useState<MainTab>('quick');
    const [settingsJson, setSettingsJson] = React.useState<string>('// Loading...');
    const [secretsJson, setSecretsJson] = React.useState<string>('// Loading...');
    const [previewURL, setPreviewURL] = React.useState<string>('');
    const [hasAmpKey, setHasAmpKey] = React.useState<boolean>(true);
    const [isApplying, setIsApplying] = React.useState(false);

    useDebouncedPreview({
        open,
        deps: [],
        fetch: async () => {
            const resp = await api.getAmpConfigPreview();
            if (resp?.success) {
                setSettingsJson(resp.settingsJson || '');
                setSecretsJson(resp.secretsJson || '');
                setPreviewURL(resp.url || '');
                setHasAmpKey(!!resp.hasKey);
            }
        },
    });

    const handleApplyConfiguration = async () => {
        setIsApplying(true);
        try {
            const response = await api.applyAmpConfig();
            if (response?.success) {
                showNotification?.(t('ampConfig.applySuccess'), 'success');
                onClose();
            } else {
                showNotification?.(response?.message || t('ampConfig.applyFailed'), 'error');
            }
        } catch (err: any) {
            showNotification?.(err?.message || t('ampConfig.applyFailed'), 'error');
        } finally {
            setIsApplying(false);
        }
    };

    return (
        <ConfigModalShell
            open={open}
            onClose={onClose}
            title={t('ampConfig.title')}
            subtitle={t('ampConfig.subtitle')}
            tabs={{
                value: mainTab,
                onChange: (value) => setMainTab(value as MainTab),
                items: [
                    { value: 'quick', label: t('ampConfig.tabQuick') },
                    { value: 'manual', label: t('ampConfig.tabManual') },
                ],
            }}
        >
            <DialogContent sx={{ p: 3 }}>
                {mainTab === 'quick' && (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                        <Box sx={{ p: 2, bgcolor: 'info.50', borderRadius: radius.row }}>
                            <Typography variant="body2">{t('ampConfig.localNote')}</Typography>
                        </Box>
                        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                            {t('ampConfig.loginNote')}
                        </Typography>
                        {!hasAmpKey && (
                            <Typography variant="body2" sx={{ color: 'warning.main' }}>
                                {t('ampConfig.noKeyWarning')}
                            </Typography>
                        )}
                        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.row, p: 2 }}>
                            <Typography variant="subtitle2" sx={{ mb: 1 }}>{t('ampConfig.filesTitle')}</Typography>
                            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.5 }}>
                                <Typography variant="body2" sx={{ fontFamily: 'monospace' }}>
                                    {AMP_SETTINGS_PATH}: amp.url = {previewURL || '…'}
                                </Typography>
                                <Typography variant="body2" sx={{ fontFamily: 'monospace' }}>
                                    {AMP_SECRETS_PATH}: apiKey@{previewURL || '…'} = {t('ampConfig.keyValueMasked')}
                                </Typography>
                            </Box>
                        </Box>
                        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                            {t('ampConfig.modelsNote')}
                        </Typography>
                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                            {t('ampConfig.accountNote')}
                        </Typography>
                    </Box>
                )}

                {mainTab === 'manual' && (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                        <ManualFileSection
                            heading={t('ampConfig.settingsHeading')}
                            description={t('ampConfig.settingsDesc')}
                            copyToClipboard={copyToClipboard}
                            tabs={[
                                {
                                    label: 'JSON',
                                    value: 'json',
                                    code: settingsJson,
                                    language: 'json',
                                    filename: `Create or update ${AMP_SETTINGS_PATH}`,
                                    copyLabel: 'settings.json',
                                    maxHeight: 160,
                                    minHeight: 120,
                                },
                            ]}
                        />
                        <ManualFileSection
                            heading={t('ampConfig.secretsHeading')}
                            description={t('ampConfig.secretsDesc')}
                            copyToClipboard={copyToClipboard}
                            tabs={[
                                {
                                    label: 'JSON',
                                    value: 'json',
                                    code: secretsJson,
                                    language: 'json',
                                    filename: `Create or update ${AMP_SECRETS_PATH}`,
                                    copyLabel: 'secrets.json',
                                    maxHeight: 160,
                                    minHeight: 120,
                                },
                            ]}
                        />
                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                            {t('ampConfig.keyNote')}
                        </Typography>
                    </Box>
                )}
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <QuickApplyActions
                    onClose={onClose}
                    onApply={handleApplyConfiguration}
                    applying={isApplying}
                />
            </DialogActions>
        </ConfigModalShell>
    );
};

export default AmpConfigModal;

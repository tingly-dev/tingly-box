import React from 'react';
import {
    Stack,
    TextField,
    Typography,
    Box,
    InputAdornment,
    IconButton,
    Link,
    Button,
    ToggleButton,
    ToggleButtonGroup,
} from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { Visibility, VisibilityOff, OpenInNew, CheckCircle as CheckCircleIcon, QrCode as QrCodeIcon } from '@/components/icons';
import { type FieldSpec } from '@/types/bot';
import { WeixinQRAuth } from './WeixinQRAuth';
import { FeishuQRAuth } from './FeishuQRAuth';
import { useTranslation } from 'react-i18next';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface BotAuthFormProps {
    platform: string;
    authType: string;
    fields: FieldSpec[];
    authData: Record<string, string>;
    onChange: (key: string, value: string) => void;
    disabled?: boolean;
    botUUID?: string;   // Existing bot UUID (edit mode); omit for new bot flow
    botName?: string;   // Bot display name (for deferred creation in add mode)
    onBindingComplete?: (botUUID: string) => void; // Callback with real bot UUID after QR binding
}

// OAuth platform help links. The i18n key is derived from the platform id
// (remoteControl.authForm.helpLinks.<platform>); defaultLabel is the English
// fallback used until that key resolves via t() at render time, since this
// map itself is module-scope and can't call the translation hook.
const oauthHelpLinks: Record<string, { url: string; defaultLabel: string }> = {
    dingtalk: {
        url: 'https://open.dingtalk.com/document/orgapp/obtain-the-appkey-and-appsecret-of-an-internal-app',
        defaultLabel: 'DingTalk Developer Docs',
    },
    feishu: {
        url: 'https://open.feishu.cn/document/home/introduction-to-feishu-platform/',
        defaultLabel: 'Feishu Developer Docs',
    },
    lark: {
        url: 'https://open.larksuite.com/document/home/introduction-to-lark-platform/',
        defaultLabel: 'Lark Developer Docs',
    },
    wecom: {
        url: 'https://work.weixin.qq.com/wework_admin/frame#/aiHelper/list',
        defaultLabel: 'WeCom Admin Console',
    },
};

export const BotAuthForm: React.FC<BotAuthFormProps> = ({
    platform,
    authType,
    fields,
    authData,
    onChange,
    disabled = false,
    botUUID,
    botName,
    onBindingComplete,
}) => {
    const { t } = useTranslation();
    const [visibleFields, setVisibleFields] = React.useState<Record<string, boolean>>({});
    const [showQR, setShowQR] = React.useState(false);

    // Feishu/Lark support one-click QR registration in addition to manual entry.
    // Default to manual when credentials already exist (edit mode), QR otherwise.
    const isFeishuFamily = (platform === 'feishu' || platform === 'lark') && authType === 'oauth';
    const hasFeishuCreds = !!(authData?.clientId && authData?.clientSecret);
    const [feishuMode, setFeishuMode] = React.useState<'qr' | 'manual'>(hasFeishuCreds ? 'manual' : 'qr');

    const toggleVisibility = (key: string) => {
        setVisibleFields(prev => ({ ...prev, [key]: !prev[key] }));
    };

    // QR code auth for Weixin
    if (authType === 'qr') {
        const isBound = !!authData?.token;

        // Show credentials if already bound and not in re-bind mode
        if (isBound && !showQR) {
            return (
                <Box sx={{ p: 2 }}>
                    <Typography variant="subtitle2" gutterBottom>
                        {t('remoteControl.authForm.weixinBindingTitle', { defaultValue: 'Weixin QR Code Binding' })}
                    </Typography>
                    <Box
                        sx={{
                            border: 1,
                            borderColor: 'divider',
                            borderRadius: radius.row,
                            p: 2,
                            bgcolor: 'background.default',
                        }}
                    >
                        <Stack spacing={1.5}>
                            <Stack direction="row" spacing={1} sx={{
                                alignItems: "center"
                            }}>
                                <CheckCircleIcon sx={{ color: 'success.main', fontSize: iconSize.lg }} />
                                <Typography
                                    variant="body2"
                                    sx={{
                                        color: "success.main",
                                        fontWeight: 500
                                    }}>
                                    {t('remoteControl.authForm.weixinAccountBound', { defaultValue: 'Weixin account bound' })}
                                </Typography>
                            </Stack>
                            {authData.bot_id && (
                                <Stack direction="row" spacing={1} sx={{
                                    alignItems: "center"
                                }}>
                                    <Typography
                                        variant="caption"
                                        sx={{
                                            color: "text.secondary",
                                            minWidth: 60
                                        }}>{t('remoteControl.authForm.botId', { defaultValue: 'Bot ID:' })}</Typography>
                                    <Tag label={authData.bot_id} look="outline" size="lg" />
                                </Stack>
                            )}
                            {authData.user_id && (
                                <Stack direction="row" spacing={1} sx={{
                                    alignItems: "center"
                                }}>
                                    <Typography
                                        variant="caption"
                                        sx={{
                                            color: "text.secondary",
                                            minWidth: 60
                                        }}>{t('remoteControl.authForm.userId', { defaultValue: 'User ID:' })}</Typography>
                                    <Tag label={authData.user_id} look="outline" size="lg" />
                                </Stack>
                            )}
                            <Button
                                startIcon={<QrCodeIcon />}
                                size="small"
                                variant="outlined"
                                onClick={() => setShowQR(true)}
                                disabled={disabled}
                                sx={{ alignSelf: 'flex-start', mt: 0.5 }}
                            >
                                {t('remoteControl.authForm.rebindAccount', { defaultValue: 'Re-bind Account' })}
                            </Button>
                        </Stack>
                    </Box>
                </Box>
            );
        }

        // Show QR scan (new bind or re-bind)
        return (
            <WeixinQRAuth
                botUUID={botUUID}
                platform={platform}
                botName={botName}
                onComplete={(realUUID) => {
                    setShowQR(false);
                    onBindingComplete?.(realUUID);
                }}
            />
        );
    }

    if (!fields || fields.length === 0) {
        return (
            <Box sx={{ p: 2, bgcolor: 'warning.main', borderRadius: radius.row }}>
                <Typography variant="body2" sx={{
                    color: "warning.contrastText"
                }}>
                    {t('remoteControl.authForm.noFieldsDefined', { defaultValue: 'No auth fields defined for this platform.' })}
                </Typography>
            </Box>
        );
    }

    const helpLink = oauthHelpLinks[platform];

    const manualFields = (
        <Stack spacing={2}>
            <Box>
                {authType === 'oauth' && (
                    <Typography variant="body2" sx={{
                        color: "text.secondary"
                    }}>
                        {t('remoteControl.authForm.oauthIntro', { defaultValue: 'Enter your App credentials from the developer console.' })}
                        {helpLink && (
                            <Link
                                href={helpLink.url}
                                target="_blank"
                                rel="noopener noreferrer"
                                sx={{ ml: 1, display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
                            >
                                {t(`remoteControl.authForm.helpLinks.${platform}`, { defaultValue: helpLink.defaultLabel })}
                                <OpenInNew fontSize="inherit" />
                            </Link>
                        )}
                    </Typography>
                )}
            </Box>
            {fields.map((field) => {
                const value = authData[field.key] || '';
                const isVisible = visibleFields[field.key] || false;

                return (
                    <TextField
                        key={field.key}
                        label={field.label}
                        placeholder={field.placeholder}
                        value={value}
                        onChange={(e) => onChange(field.key, e.target.value)}
                        fullWidth
                        size="small"
                        type={field.secret && !isVisible ? 'password' : 'text'}
                        required={field.required}
                        disabled={disabled}
                        helperText={field.helperText || (field.secret ? t('remoteControl.authForm.storedSecurely', { defaultValue: 'This will be stored securely' }) : '')}
                        slotProps={{
                            inputLabel: { shrink: true },
                            input: field.secret ? {
                                endAdornment: (
                                    <InputAdornment position="end">
                                        <IconButton
                                            onClick={() => toggleVisibility(field.key)}
                                            edge="end"
                                            size="small"
                                        >
                                            {isVisible ? <VisibilityOff fontSize="small" /> : <Visibility fontSize="small" />}
                                        </IconButton>
                                    </InputAdornment>
                                ),
                            } : undefined,
                        }}
                    />
                );
            })}
        </Stack>
    );

    if (isFeishuFamily) {
        return (
            <Stack spacing={2}>
                <ToggleButtonGroup
                    value={feishuMode}
                    exclusive
                    size="small"
                    onChange={(_, v) => v && setFeishuMode(v)}
                    disabled={disabled}
                >
                    <ToggleButton value="qr">
                        <QrCodeIcon fontSize="small" sx={{ mr: 0.5 }} />
                        {t('remoteControl.authForm.scanQrOption', { defaultValue: 'One-click (scan QR)' })}
                    </ToggleButton>
                    <ToggleButton value="manual">{t('remoteControl.authForm.manualOption', { defaultValue: 'Enter manually' })}</ToggleButton>
                </ToggleButtonGroup>
                {feishuMode === 'qr' ? (
                    <FeishuQRAuth
                        botUUID={botUUID}
                        platform={platform}
                        botName={botName}
                        onComplete={(realUUID) => onBindingComplete?.(realUUID)}
                    />
                ) : (
                    manualFields
                )}
            </Stack>
        );
    }

    return manualFields;
};

export default BotAuthForm;

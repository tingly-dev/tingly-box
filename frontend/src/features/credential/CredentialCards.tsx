import { ApiStyleBadge } from '@/components/ApiStyleBadge';
import { ProviderLabel } from '@/components/ProviderLogo';
import { Edit, ListAlt, MoreVert } from '@/components/icons';
import { ProxySwitch, type ProxyControl } from './ProxySwitch';
import { QuotaCell } from './QuotaCell';
import type { RedeemOutcome } from './useProviderQuota';
import type { Provider } from '@/types/provider';
import type { ProviderQuota } from '@/types/quota';
import { Box, IconButton, Paper, Stack, Switch, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { MouseEvent, ReactNode } from 'react';
import { tableCardSx, tableCell } from '@tingly/ui/theme/table';
import { transition } from '@tingly/ui/theme/motion';
import { grid, gridMin } from '@tingly/ui/theme/responsive';

interface Props {
    providers: Provider[];
    onEdit?: (uuid: string) => void;
    onToggle?: (uuid: string) => void;
    proxy?: ProxyControl;
    onModels: (uuid: string) => void;
    onMore: (event: MouseEvent<HTMLElement>, uuid: string) => void;
    providerQuotas?: Record<string, ProviderQuota>;
    refreshingQuotas?: Set<string>;
    onQuotaRefresh?: (uuid: string) => void;
    onQuotaRedeem?: (uuid: string, rewardId: string) => Promise<RedeemOutcome>;
    /** The kind's detail: expires-at (OAuth) or the key hint with its actions (API key). */
    renderDetail: (provider: Provider) => ReactNode;
}

/**
 * The card view of the credential tables: one card per credential, holding the same
 * cells in the same order as a table row (identity and subtitle, API style, detail,
 * quota, status, actions). It uses the table's own frame, cell padding and type scale,
 * so switching between table and cards only changes the shape, not the information.
 */
export function CredentialCards({ providers, onEdit, onToggle, proxy, onModels, onMore, providerQuotas, refreshingQuotas, onQuotaRefresh, onQuotaRedeem, renderDetail }: Props) {
    const { t } = useTranslation();
    return (
        <Box sx={{ display: 'grid', gridTemplateColumns: grid.fill(gridMin.wideCard), gap: 1.5 }}>
            {providers.map(provider => {
                const { uuid, name, api_base_openai, api_base_anthropic } = provider;
                const oauth = provider.auth_type === 'oauth';
                const dual = Boolean(api_base_openai && api_base_anthropic);
                const subtitle = oauth ? (provider.oauth_detail?.issuer || 'OAuth') : dual ? t('credentialPage.twoEndpoints') : provider.api_base;
                const cell = { px: tableCell.regular.x, py: tableCell.regular.y };
                return (
                    <Paper
                        key={uuid}
                        elevation={0}
                        className="proxy-row"
                        sx={{
                            ...tableCardSx,
                            px: cell.px,
                            py: cell.py,
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 1,
                            minWidth: 0,
                            transition: transition('background-color'),
                            '&:hover': { bgcolor: 'action.hover' },
                        }}
                    >
                        <Stack direction="row" spacing={1} sx={{ alignItems: 'center', minWidth: 0 }}>
                            <ProviderLabel provider={provider} size={24} gap={1.5}>
                                <Tooltip arrow title={<Box sx={{ overflowWrap: 'anywhere' }}>
                                    <strong>{name}</strong>
                                    {dual ? <><div>OpenAI · {api_base_openai}</div><div>Anthropic · {api_base_anthropic}</div></>
                                        : <div>{subtitle || '—'}</div>}
                                    <div>UUID · {uuid}</div>
                                </Box>}>
                                    <Box tabIndex={0} sx={{ minWidth: 0 }}>
                                        <Typography variant="body2" noWrap sx={{ fontWeight: 600 }}>{name}</Typography>
                                        <Typography variant="caption" noWrap color="text.secondary" sx={{ display: 'block' }}>{subtitle || '—'}</Typography>
                                    </Box>
                                </Tooltip>
                            </ProviderLabel>
                            <Box sx={{ flex: 1 }} />
                            <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', flexShrink: 0 }}>
                                {dual ? <>
                                    <ApiStyleBadge apiStyle="openai" minimal minimalSize="medium" />
                                    <ApiStyleBadge apiStyle="anthropic" minimal minimalSize="medium" />
                                </> : <ApiStyleBadge apiStyle={provider.api_style} minimal minimalSize="medium" />}
                            </Stack>
                            <Switch
                                checked={provider.enabled}
                                size="small"
                                color="success"
                                onChange={() => onToggle?.(uuid)}
                                slotProps={{ input: { 'aria-label': `${t('credentialPage.status')}: ${name}` } }}
                            />
                        </Stack>
                        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', minWidth: 0, flexWrap: 'wrap', rowGap: 0.5 }}>
                            <Box sx={{ minWidth: 0 }}>{renderDetail(provider)}</Box>
                            <Box sx={{ flex: 1 }} />
                            {onQuotaRefresh && (
                                <QuotaCell
                                    quota={providerQuotas?.[uuid]}
                                    refreshing={refreshingQuotas?.has(uuid) ?? false}
                                    onRefresh={() => onQuotaRefresh(uuid)}
                                    onRedeem={onQuotaRedeem && (id => onQuotaRedeem(uuid, id))}
                                />
                            )}
                            <Stack direction="row" sx={{ alignItems: 'center', flexShrink: 0 }}>
                                <ProxySwitch provider={provider} proxy={proxy} />
                                {onEdit && (
                                    <Tooltip title={t('common.edit')}>
                                        <IconButton size="small" aria-label={`Edit ${name}`} onClick={() => onEdit(uuid)}><Edit fontSize="small" /></IconButton>
                                    </Tooltip>
                                )}
                                <Tooltip title={t('credentialPage.modelsLabel')}>
                                    <IconButton size="small" aria-label={`Models for ${name}`} onClick={() => onModels(uuid)}><ListAlt fontSize="small" /></IconButton>
                                </Tooltip>
                                <Tooltip title={t('providerTable.columns.actions')}>
                                    <IconButton size="small" aria-label={`More actions for ${name}`} onClick={e => onMore(e, uuid)}><MoreVert fontSize="small" /></IconButton>
                                </Tooltip>
                            </Stack>
                        </Stack>
                    </Paper>
                );
            })}
        </Box>
    );
}


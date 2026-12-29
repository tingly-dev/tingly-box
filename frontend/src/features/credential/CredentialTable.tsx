import type { ComponentProps } from 'react';
import { Box, IconButton, Stack, Switch, Table, TableBody, TableCell, TableHead, TableRow, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { ApiStyleBadge } from '@/components/ApiStyleBadge';
import { ProviderLabel } from '@/components/ProviderLogo';
import { Edit, ListAlt, MoreVert } from '@/components/icons';
import { CredentialCards } from './CredentialCards';
import { ProxySwitch } from './ProxySwitch';
import { QuotaCell } from './QuotaCell';

type Props = ComponentProps<typeof CredentialCards> & {
    layout: 'table' | 'card';
    kind: 'oauth' | 'apiKey';
};

// The app sidebar can leave a narrow content pane even on desktop.
const compact = '@container (max-width: 759px)';
const mobile = '@container (max-width: 499px)';

export function CredentialTable({layout, kind, renderDetail, ...props}: Props) {
    const {t} = useTranslation();
    if (layout !== 'table') return <CredentialCards {...props} renderDetail={renderDetail}/>;


    const {providers, onToggle, onEdit, onModels, onMore, proxy, onQuotaRefresh, providerQuotas, refreshingQuotas, onQuotaRedeem} = props;
    const oauth = kind === 'oauth';
    const detailLabel = oauth ? t('credentialPage.expiresAt') : t('providerTable.columns.apiKey');
    const section = oauth ? t('credentialPage.sectionOAuth') : t('credentialPage.sectionApiKeys');

    return (
        <Table aria-label={section} sx={{
            tableLayout: 'fixed',
            // The card around the table is its frame: the last row drops its rule so it
            // does not double the card's bottom edge.
            '& .MuiTableBody-root .MuiTableRow-root:last-of-type > .MuiTableCell-root': { borderBottom: 0 },
            [compact]: {
                display: 'block',
                '& thead': {display: 'none'},
                '& tbody': {display: 'block'},
                '& tr': {
                    display: 'grid', alignItems: 'center', gap: 0.75, p: 1.5,
                    gridTemplateColumns: 'minmax(0, 1fr) 184px 136px',
                    gridTemplateAreas: '"name style status" "detail quota actions"',
                    '&:not(:last-child)': {borderBottom: 1, borderColor: 'divider'},
                },
                '& tr > .MuiTableCell-root.MuiTableCell-body': {p: 0, minWidth: 0, border: 0},
            },
            [mobile]: {
                '& tr': {
                    gridTemplateColumns: 'minmax(0, 1fr) 184px',
                    gridTemplateAreas: '"name style" "detail quota" "status actions"',
                },
            },
            '@container (max-width: 379px)': {
                '& tr': {gridTemplateColumns: "minmax(0, 1fr) auto", gridTemplateAreas: '"name name" "detail style" "quota quota" "status actions"'},
            },
        }}>
            <TableHead>
                <TableRow>
                    <TableCell>{t('providerTable.columns.name')}</TableCell>
                    <TableCell align="center" sx={{width: 86}}>{t('providerTable.columns.apiStyle')}</TableCell>
                    <TableCell sx={{width: 148}}>{detailLabel}</TableCell>
                    {onQuotaRefresh && <TableCell sx={{width: 'max(184px, 20%)'}}>{t('credentialPage.quotaLabel')}</TableCell>}
                    <TableCell align="center" sx={{width: 78}}>{t('credentialPage.status')}</TableCell>
                    <TableCell align="right" sx={{width: 158}}>{t('providerTable.columns.actions')}</TableCell>
                </TableRow>
            </TableHead>
            <TableBody>
                {providers.map(provider => {
                    const {uuid, name, api_base_openai, api_base_anthropic} = provider;
                    const dual = api_base_openai && api_base_anthropic;
                    const subtitle = oauth ? provider.oauth_detail?.issuer || 'OAuth'
                        : dual ? t('credentialPage.twoEndpoints') : provider.api_base;
                    return (
                        <TableRow key={uuid} hover className="proxy-row">
                            <TableCell sx={{gridArea: 'name'}}>
                                <ProviderLabel provider={provider} size={24} gap={1.5}>
                                    <Tooltip arrow title={<Box sx={{overflowWrap: 'anywhere'}}>
                                        <strong>{name}</strong>
                                        {dual ? <><div>OpenAI · {api_base_openai}</div><div>Anthropic · {api_base_anthropic}</div></>
                                            : <div>{subtitle}</div>}
                                        <div>UUID · {uuid}</div>
                                    </Box>}>
                                        <Box tabIndex={0} sx={{minWidth: 0}}>
                                            <Typography variant="body2" noWrap sx={{fontWeight: 600}}>{name}</Typography>
                                            <Typography variant="caption" noWrap color="text.secondary" sx={{display: 'block'}}>{subtitle || '—'}</Typography>
                                        </Box>
                                    </Tooltip>
                                </ProviderLabel>
                            </TableCell>
                            <TableCell sx={{gridArea: 'style'}}>
                                <Stack direction="row" spacing={0.5} sx={{justifyContent: 'center', [compact]: {justifyContent: 'flex-start'}, [mobile]: {justifyContent: 'flex-end'}}}>
                                    {dual ? <>
                                        <ApiStyleBadge apiStyle="openai" minimal minimalSize="medium"/>
                                        <ApiStyleBadge apiStyle="anthropic" minimal minimalSize="medium"/>
                                    </> : <ApiStyleBadge apiStyle={provider.api_style} minimal minimalSize="medium"/>}
                                </Stack>
                            </TableCell>
                            <TableCell sx={{gridArea: 'detail'}}>
                                <Typography variant="caption" color="text.secondary" sx={{display: 'none', [compact]: {display: 'block'}}}>{detailLabel}</Typography>
                                {renderDetail(provider)}
                            </TableCell>
                            {onQuotaRefresh && <TableCell sx={{gridArea: 'quota'}}>
                                <Typography variant="caption" color="text.secondary" sx={{display: 'none', [compact]: {display: 'block'}}}>{t('credentialPage.quotaLabel')}</Typography>
                                <QuotaCell quota={providerQuotas?.[uuid]} refreshing={refreshingQuotas?.has(uuid) ?? false}
                                    onRefresh={() => onQuotaRefresh(uuid)} onRedeem={onQuotaRedeem && (id => onQuotaRedeem(uuid, id))}/>
                            </TableCell>}
                            <TableCell align="center" sx={{gridArea: 'status', [compact]: {textAlign: 'right'}, [mobile]: {textAlign: 'left'}}}>
                                <Switch checked={provider.enabled} size="small" color="success" onChange={() => onToggle?.(uuid)}
                                    slotProps={{input: {'aria-label': `${t('credentialPage.status')}: ${name}`}}}/>
                            </TableCell>
                            <TableCell sx={{gridArea: 'actions'}}>
                                <Stack direction="row" sx={{alignItems: 'center', justifyContent: 'flex-end'}}>
                                    <ProxySwitch provider={provider} proxy={proxy}/>
                                    {onEdit && <Tooltip title={t('common.edit')}>
                                        <IconButton size="small" aria-label={`Edit ${name}`} onClick={() => onEdit(uuid)}><Edit fontSize="small"/></IconButton>
                                    </Tooltip>}
                                    <Tooltip title={t('credentialPage.modelsLabel')}>
                                        <IconButton size="small" aria-label={`Models for ${name}`} onClick={() => onModels(uuid)}><ListAlt fontSize="small"/></IconButton>
                                    </Tooltip>
                                    <Tooltip title={t('providerTable.columns.actions')}>
                                        <IconButton size="small" aria-label={`More actions for ${name}`} onClick={e => onMore(e, uuid)}><MoreVert fontSize="small"/></IconButton>
                                    </Tooltip>
                                </Stack>
                            </TableCell>
                        </TableRow>
                    );
                })}
            </TableBody>
        </Table>
    );
}

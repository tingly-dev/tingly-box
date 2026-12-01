import { useId, useState } from 'react';
import { Alert, Button, Chip, MenuItem, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { radius } from '@tingly/ui/theme/radius';
import type { MCPCatalogTool, MCPSourceConfig } from '../../features/mcp/types';

type Operation = 'search' | 'fetch';
const backendNames: Record<string, string> = { deepseek: 'DeepSeek', serper: 'Serper', jina: 'Jina Reader' };
const emptyTools: MCPCatalogTool[] = [];
const backendKey = (op: Operation) => `WEB_${op.toUpperCase()}_BACKEND`;
const savedBackend = (source: MCPSourceConfig, op: Operation) => {
    const value = source.env?.[backendKey(op)]?.trim().toLowerCase();
    // Unset/auto defaults to DeepSeek for both tools, with or without a token;
    // a missing token errors on use.
    return !value || value === 'auto' ? 'deepseek' : value;
};

export default function WebtoolsSettings({ source, tools = emptyTools, onSave }: {
    source: MCPSourceConfig;
    tools?: MCPCatalogTool[];
    onSave: (patch: MCPSourceConfig) => Promise<void>;
}) {
    const { t } = useTranslation();
    const id = useId();
    const label = (key: string, fallback: string) => t(`mcp.workspace.${key}`, { defaultValue: fallback });
    // Keys are stored as plain connection env values (the same place as the
    // Serper key); the fields are masked and only written on save.
    const [serperKey, setSerperKey] = useState(source.env?.SERPER_API_KEY || '');
    const [deepseekKey, setDeepseekKey] = useState(source.env?.DEEPSEEK_API_KEY || '');
    // Only explicit user edits are stored; otherwise the select starts from
    // the saved backend (or the DeepSeek default).
    const [editedBackends, setEditedBackends] = useState<Partial<Record<Operation, string>>>({});
    const operations: Operation[] = ['search', 'fetch'];
    const backends: Record<Operation, string> = {
        search: editedBackends.search ?? savedBackend(source, 'search'),
        fetch: editedBackends.fetch ?? savedBackend(source, 'fetch'),
    };
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    // Search and Fetch are the same DeepSeek account, so they share one token.
    const anyDeepSeek = operations.some((op) => backends[op] === 'deepseek');
    const dirty = serperKey !== (source.env?.SERPER_API_KEY || '') || deepseekKey !== (source.env?.DEEPSEEK_API_KEY || '')
        || operations.some((op) => backends[op] !== savedBackend(source, op));
    // A missing DeepSeek token does not block saving: DeepSeek is the default and
    // an empty token surfaces an actionable error on use.
    const invalid = operations.some((op) => !['deepseek', op === 'search' ? 'serper' : 'jina'].includes(backends[op]));
    const save = async () => {
        setSaving(true);
        setError('');
        try {
            const env = { ...source.env };
            if (serperKey.trim()) env.SERPER_API_KEY = serperKey.trim();
            else delete env.SERPER_API_KEY;
            if (deepseekKey.trim()) env.DEEPSEEK_API_KEY = deepseekKey.trim();
            else delete env.DEEPSEEK_API_KEY;
            for (const op of operations) env[backendKey(op)] = backends[op];
            // The DeepSeek token is entered directly; drop obsolete provider
            // selections so the old "choose a credential" state cannot linger.
            delete env.WEB_SEARCH_PROVIDER_UUID;
            delete env.WEB_FETCH_PROVIDER_UUID;
            await onSave({ id: source.id, env });
            setSerperKey(serperKey.trim());
            setDeepseekKey(deepseekKey.trim());
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setSaving(false);
        }
    };
    const credentialSource = (backend?: string) => {
        if (backend === 'serper') return label('webtoolsSerperCredential', 'SERPER_API_KEY in this connection’s settings.');
        if (backend === 'jina') return label('webtoolsJinaCredential', 'No configuration required. Jina Reader uses anonymous access.');
        if (backend === 'deepseek') return label('webtoolsDeepSeekTokenSource', 'DEEPSEEK_API_KEY in this connection’s settings.');
        return label('webtoolsUnknown', 'Not checked');
    };
    return (
        <Stack spacing={2}>
            <Typography variant="body2" color="text.secondary">
                {label('webtoolsSetupHint', 'Choose a source for each tool, then configure its authentication. DeepSeek uses a pasted token; Serper needs an API key. Search and Fetch are independent.')}
            </Typography>
            {error && <Alert severity="error">{error}</Alert>}
            {dirty && <Alert severity="info">{label('webtoolsUnsaved', 'Unsaved changes. Status below describes the saved configuration, not these edits.')}</Alert>}
            {source.enabled === false && <Alert severity="warning">{label('webtoolsSourceOff', 'This source is off. Save settings here, then enable the tools to use them.')}</Alert>}
            {anyDeepSeek && <Stack spacing={1.5} component="section" aria-label="DeepSeek"
                sx={{ p: 2, border: '1px solid', borderColor: 'divider', borderRadius: radius.row }}>
                <Typography variant="subtitle2">DeepSeek</Typography>
                <TextField
                    id={`${id}-deepseek`}
                    label={label('deepseekAPIKey', 'DeepSeek token')}
                    type="password"
                    autoComplete="off"
                    value={deepseekKey}
                    onChange={(e) => setDeepseekKey(e.target.value)}
                    helperText={label('deepseekAPIKeyHint', 'DEEPSEEK_API_KEY — required when Search or Fetch uses DeepSeek. Shared by both; leave blank to remove the saved token.')}
                    disabled={saving}
                    fullWidth
                />
            </Stack>}
            {operations.map((op) => {
                const value = backends[op];
                const choices = op === 'search' ? ['deepseek', 'serper'] : ['deepseek', 'jina'];
                const tool = tools.find((item) => item.name === `mcp_web_${op}`);
                return (
                    <Stack key={op} spacing={1.5} component="section" aria-label={op === 'search' ? 'Search' : 'Fetch'}
                        sx={{ p: 2, border: '1px solid', borderColor: 'divider', borderRadius: radius.row }}>
                        <Typography variant="subtitle2">{op === 'search' ? 'Search' : 'Fetch'}</Typography>
                        <TextField select fullWidth id={`${id}-${op}`} value={value} disabled={saving}
                            label={op === 'search' ? label('webtoolsSearchBackend', 'Search source') : label('webtoolsFetchBackend', 'Fetch source')}
                            onChange={(e) => setEditedBackends({ ...editedBackends, [op]: e.target.value })}>
                            {choices.map((choice) => <MenuItem key={choice} value={choice}>{backendNames[choice]}</MenuItem>)}
                            {!choices.includes(value) && <MenuItem value={value} disabled>{value}</MenuItem>}
                        </TextField>
                        {value === 'deepseek' && <Typography variant="body2" color="text.secondary">
                            {label('webtoolsDeepSeekUsesToken', 'Uses the DeepSeek token above.')}
                        </Typography>}
                        {value === 'serper' && <TextField
                            id={`${id}-serper`} label={label('serperAPIKey', 'Serper API key')}
                            type="password" autoComplete="off" value={serperKey}
                            onChange={(e) => setSerperKey(e.target.value)}
                            helperText={label('serperAPIKeyHint', 'Only used by Serper Search. Kept when switching sources; never affects Fetch.')}
                            disabled={saving} fullWidth
                        />}
                        {value === 'jina' && <Typography variant="body2" color="text.secondary">{credentialSource('jina')}</Typography>}
                        <Stack spacing={0.75} sx={{ pt: 1, borderTop: '1px solid', borderColor: 'divider' }}>
                            <Stack direction="row" sx={{ gap: 1, alignItems: 'center', flexWrap: 'wrap' }}>
                                <Typography variant="body2">
                                    {label('webtoolsAppliedBackend', 'Actual source (saved)')}: {backendNames[tool?.backend || ''] || '—'}
                                </Typography>
                                <Chip size="small" variant="outlined"
                                    color={tool?.ready === true ? 'success' : tool?.ready === false ? 'warning' : 'default'}
                                    label={tool?.ready === true ? label('webtoolsReady', 'Configuration ready') : tool?.ready === false
                                        ? label('webtoolsNotReady', 'Not ready') : label('webtoolsUnknown', 'Not checked')} />
                            </Stack>
                            <Typography variant="caption" color="text.secondary">
                                {label('webtoolsCredentialSource', 'Credential source')}: {credentialSource(tool?.backend)}
                            </Typography>
                        </Stack>
                    </Stack>
                );
            })}
            <Typography variant="caption" color="text.secondary">
                {label('webtoolsReadinessHint', 'Readiness checks configuration, not balance or connectivity. Use Test tool to verify a live request. Enable each tool separately.')}
            </Typography>
            <Alert severity="info">
                {label('webtoolsPrivacyHint', 'Queries and URLs are sent to the selected backend (DeepSeek, Serper or Jina Reader). DeepSeek is billed per successful request. Only explicitly provided original questions are sent to search.')}
            </Alert>
            <Button variant="contained" disabled={saving || invalid} onClick={() => void save()}>
                {label('saveWebtools', 'Save web tool settings')}
            </Button>
        </Stack>
    );
}

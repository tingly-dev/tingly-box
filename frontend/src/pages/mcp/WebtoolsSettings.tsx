import { useId, useState } from 'react';
import { Alert, Button, Chip, MenuItem, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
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

// One compact grid: a source select + a ready chip per tool, then only the
// credential rows the chosen sources actually need (DeepSeek token shared by
// both; Serper key only when Search uses Serper; Jina needs none). Storage keys
// are unchanged (WEB_*_BACKEND, DEEPSEEK_API_KEY, SERPER_API_KEY).
export default function WebtoolsSettings({ source, tools = emptyTools, onSave }: {
    source: MCPSourceConfig;
    tools?: MCPCatalogTool[];
    onSave: (patch: MCPSourceConfig) => Promise<void>;
}) {
    const { t } = useTranslation();
    const id = useId();
    const label = (key: string, fallback: string) => t(`mcp.workspace.${key}`, { defaultValue: fallback });
    // Keys are stored as plain connection env values; fields are masked and only
    // written on save.
    const [serperKey, setSerperKey] = useState(source.env?.SERPER_API_KEY || '');
    const [deepseekKey, setDeepseekKey] = useState(source.env?.DEEPSEEK_API_KEY || '');
    // Only explicit user edits are stored; otherwise the select starts from the
    // saved backend (or the DeepSeek default).
    const [editedBackends, setEditedBackends] = useState<Partial<Record<Operation, string>>>({});
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const operations: Operation[] = ['search', 'fetch'];
    const backends: Record<Operation, string> = {
        search: editedBackends.search ?? savedBackend(source, 'search'),
        fetch: editedBackends.fetch ?? savedBackend(source, 'fetch'),
    };
    const anyDeepSeek = operations.some((op) => backends[op] === 'deepseek');
    const serperSearch = backends.search === 'serper';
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
    const readyChip = (tool?: MCPCatalogTool) => (
        <Chip
            size="small"
            variant="outlined"
            color={tool?.ready === true ? 'success' : tool?.ready === false ? 'warning' : 'default'}
            label={
                tool?.ready === true
                    ? label('webtoolsReady', 'Configuration ready')
                    : tool?.ready === false
                      ? label('webtoolsNotReady', 'Not ready')
                      : label('webtoolsUnknown', 'Not checked')
            }
        />
    );
    return (
        <Stack spacing={2}>
            <Typography variant="body2" color="text.secondary">
                {label(
                    'webtoolsFormHint',
                    'Pick a source per tool — not locked to DeepSeek. Ready means configured, not balance.'
                )}
            </Typography>
            {error && <Alert severity="error">{error}</Alert>}
            {dirty && (
                <Alert severity="info">
                    {label('webtoolsUnsaved', 'Unsaved changes. Status reflects the saved configuration, not these edits.')}
                </Alert>
            )}
            {source.enabled === false && (
                <Alert severity="warning">
                    {label('webtoolsSourceOff', 'This source is off. Save settings here, then enable the tools to use them.')}
                </Alert>
            )}
            <Stack spacing={1.5}>
                {operations.map((op) => {
                    const value = backends[op];
                    const choices = op === 'search' ? ['deepseek', 'serper'] : ['deepseek', 'jina'];
                    const tool = tools.find((item) => item.name === `mcp_web_${op}`);
                    const hint = op === 'search' && value === 'serper'
                        ? label('searchNeedsSerperKey', 'Needs a Serper key below.')
                        : op === 'fetch' && value === 'jina'
                          ? label('fetchJinaNoKey', 'No key needed.')
                          : undefined;
                    return (
                        <Stack key={op} direction="row" sx={{ alignItems: 'center', gap: 1.5 }}>
                            <Typography variant="body2" sx={{ width: 52 }}>
                                {op === 'search' ? 'Search' : 'Fetch'}
                            </Typography>
                            <TextField
                                select
                                size="small"
                                id={`${id}-${op}`}
                                value={value}
                                disabled={saving}
                                sx={{ flex: 1, minWidth: 0 }}
                                label={op === 'search' ? label('webtoolsSearchBackend', 'Search source') : label('webtoolsFetchBackend', 'Fetch source')}
                                onChange={(e) => setEditedBackends({ ...editedBackends, [op]: e.target.value })}
                                helperText={hint}
                            >
                                {choices.map((choice) => <MenuItem key={choice} value={choice}>{backendNames[choice]}</MenuItem>)}
                                {!choices.includes(value) && <MenuItem value={value} disabled>{value}</MenuItem>}
                            </TextField>
                            {readyChip(tool)}
                        </Stack>
                    );
                })}
            </Stack>
            {anyDeepSeek || serperSearch ? (
                <Stack spacing={1.5} sx={{ pt: 1.5, borderTop: '1px solid', borderColor: 'divider' }}>
                    {anyDeepSeek && (
                        <TextField
                            id={`${id}-deepseek`}
                            label={label('deepseekAPIKey', 'DeepSeek token')}
                            type="password"
                            autoComplete="off"
                            value={deepseekKey}
                            onChange={(e) => setDeepseekKey(e.target.value)}
                            helperText={label('deepseekTokenShared', 'Shared by Search and Fetch.')}
                            disabled={saving}
                            fullWidth
                        />
                    )}
                    {serperSearch && (
                        <TextField
                            id={`${id}-serper`}
                            label={label('serperAPIKey', 'Serper API key')}
                            type="password"
                            autoComplete="off"
                            value={serperKey}
                            onChange={(e) => setSerperKey(e.target.value)}
                            helperText={label('serperKeySearchOnly', 'Used by Serper Search only.')}
                            disabled={saving}
                            fullWidth
                        />
                    )}
                </Stack>
            ) : null}
            <Typography variant="caption" color="text.secondary">
                {label(
                    'webtoolsFormNote',
                    'Ready checks configuration, not balance. Queries and URLs go to the chosen backend.'
                )}
            </Typography>
            <Button variant="contained" disabled={saving || invalid} onClick={() => void save()}>
                {label('saveWebtools', 'Save web tool settings')}
            </Button>
        </Stack>
    );
}

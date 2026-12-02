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

// A stable grid: one source select + ready chip per tool, and both credentials
// always listed with a "used when …" caption (so they can be prepared ahead of
// a switch, and the form never reflows). It is a plain form: the credential the
// current sources need is native-required, so the browser blocks an incomplete
// submit; the backend stays the authority. Storage keys are unchanged
// (WEB_*_BACKEND, DEEPSEEK_API_KEY, SERPER_API_KEY).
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
    // Native-required only when the source needs it and no key is saved yet, so a
    // saved key can still be cleared to remove it.
    const needDeepseek = anyDeepSeek && !source.env?.DEEPSEEK_API_KEY?.trim();
    const needSerper = serperSearch && !source.env?.SERPER_API_KEY?.trim();
    const dirty = serperKey !== (source.env?.SERPER_API_KEY || '') || deepseekKey !== (source.env?.DEEPSEEK_API_KEY || '')
        || operations.some((op) => backends[op] !== savedBackend(source, op));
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
        <Stack
            spacing={2}
            component="form"
            onSubmit={(event) => {
                event.preventDefault();
                void save();
            }}
        >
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
                                helperText={op === 'fetch' && value === 'jina' ? label('fetchJinaNoKey', 'No key needed.') : undefined}
                            >
                                {choices.map((choice) => <MenuItem key={choice} value={choice}>{backendNames[choice]}</MenuItem>)}
                                {!choices.includes(value) && <MenuItem value={value} disabled>{value}</MenuItem>}
                            </TextField>
                            {readyChip(tool)}
                        </Stack>
                    );
                })}
            </Stack>
            <Stack spacing={1.5} sx={{ pt: 1.5, borderTop: '1px solid', borderColor: 'divider' }}>
                <TextField
                    id={`${id}-deepseek`}
                    label={label('deepseekAPIKey', 'DeepSeek token')}
                    type="password"
                    autoComplete="off"
                    value={deepseekKey}
                    onChange={(e) => setDeepseekKey(e.target.value)}
                    slotProps={{ htmlInput: { required: needDeepseek } }}
                    helperText={label('deepseekTokenShared', 'Used when Search or Fetch uses DeepSeek.')}
                    disabled={saving}
                    fullWidth
                />
                <TextField
                    id={`${id}-serper`}
                    label={label('serperAPIKey', 'Serper API key')}
                    type="password"
                    autoComplete="off"
                    value={serperKey}
                    onChange={(e) => setSerperKey(e.target.value)}
                    slotProps={{ htmlInput: { required: needSerper } }}
                    helperText={label('serperKeySearchOnly', 'Used when Search uses Serper.')}
                    disabled={saving}
                    fullWidth
                />
            </Stack>
            <Typography variant="caption" color="text.secondary">
                {label(
                    'webtoolsFormNote',
                    'Ready checks configuration, not balance. Queries and URLs go to the chosen backend.'
                )}
            </Typography>
            <Button type="submit" variant="contained" disabled={saving || invalid}>
                {label('saveWebtools', 'Save web tool settings')}
            </Button>
        </Stack>
    );
}

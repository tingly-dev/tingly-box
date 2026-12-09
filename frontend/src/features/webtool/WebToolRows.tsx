import { useState } from 'react';
import { Box, Button, Checkbox, Chip, IconButton, MenuItem, TextField, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Close } from '@/components/icons';
import { api } from '@/services/api';
import WebToolProxyField from './WebToolProxyField';
import {
    BACKEND_LABELS,
    TOOL_LABELS,
    WEB_TOOLS,
    WEB_TOOL_NONE,
    draftBackend,
    effectiveTools,
    keyEnvFor,
    keyInvalid,
    keyNeed,
    proxyRequest,
    rowState,
    toggleRuleTool,
    type Inherited,
    type RowState,
    type WebToolDraft,
    type WebToolSetup,
} from './webToolUtils';

const STATE_COLOR: Record<RowState, 'success' | 'warning' | 'error'> = { ready: 'success', needs_key: 'warning', invalid: 'error' };

export interface WebToolRowsProps {
    setup: WebToolSetup;
    draft: WebToolDraft;
    onDraftChange: (draft: WebToolDraft) => void;
    /** The rule's web_tool; when given, a checkbox column picks the tools for this rule. */
    rule?: { value: string; inherited: Inherited; onChange: (value: string) => void };
    disabled?: boolean;
}

/**
 * One row per web tool: [✓] tool · source · token · status · Test. Source and
 * token are shared by every rule; when both rows use DeepSeek they edit the
 * same token. Saved keys are never shown, only their hint.
 */
export default function WebToolRows({ setup, draft, onDraftChange, rule, disabled }: WebToolRowsProps) {
    const { t } = useTranslation();
    const [testing, setTesting] = useState('');
    const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);
    // A rule with no web_tool of its own follows its agent's Web Tool toggle:
    // its ticks are shown grey and the first change makes the selection its own.
    const following = !!rule && rule.value.trim() === '' && rule.inherited.tools.length > 0;
    const own = !!rule && rule.value.trim() !== '';
    const selected = rule ? effectiveTools(rule.value, rule.inherited) : undefined;
    const columns = `${selected ? '28px ' : ''}84px 148px minmax(180px, 1fr) 116px 44px`;

    const keyPlaceholder = (keyEnv: string) => {
        if (!keyEnv) return t('webToolRows.noKey');
        if (draft.keys[keyEnv] === '') return t('webToolRows.removed');
        const saved = setup.keys?.[keyEnv];
        if (saved?.set) return saved.hint ? t('webToolRows.savedHint', { hint: saved.hint }) : t('webToolRows.saved');
        if (keyEnv === 'SERPER_API_KEY') return t('mcp.workspace.serperAPIKey');
        if (keyEnv === 'KEENABLE_API_KEY') return t('mcp.workspace.keenableAPIKey');
        if (keyEnv === 'JINA_API_KEY') return t('webToolRows.jinaKeyOptional');
        return t('mcp.workspace.deepseekAPIKey');
    };

    const runTest = async (tool: string) => {
        const backend = draftBackend(setup, draft, tool);
        const key = draft.keys[keyEnvFor(backend)];
        setTesting(tool);
        setResult(null);
        const res = await api.testWebTool({ tool, backend, key: key?.trim() || undefined, proxy: proxyRequest(setup, draft) });
        setTesting('');
        setResult(res?.success
            ? { ok: true, text: t('webToolRows.testOk', { tool: TOOL_LABELS[tool], ms: res.elapsed_ms ?? 0 }) }
            : { ok: false, text: t('webToolRows.testFailed', { tool: TOOL_LABELS[tool], error: res?.error || '' }) });
    };

    return (
        <Box>
            <Box sx={{ display: 'grid', gridTemplateColumns: columns, gap: 1.25, alignItems: 'center', pb: 0.5 }}>
                {selected && <span />}
                <span />
                <Typography variant="caption" color="text.secondary">{t('webToolRows.source')}</Typography>
                <Typography variant="caption" color="text.secondary">{t('webToolRows.token')}</Typography>
                <Typography variant="caption" color="text.secondary">{t('webToolRows.status')}</Typography>
                <span />
            </Box>
            {WEB_TOOLS.map((tool) => {
                const row = setup.tools?.find((item) => item.name === tool);
                const backend = draftBackend(setup, draft, tool);
                const keyEnv = keyEnvFor(backend);
                const edited = keyEnv ? draft.keys[keyEnv] : undefined;
                // A tool this rule does not use gets no status.
                const state = selected && !selected.includes(tool) ? null : rowState(setup, draft, tool);
                const savedKey = keyEnv ? setup.keys?.[keyEnv] : undefined;
                const invalid = keyInvalid(edited);
                return (
                    <Box
                        key={tool}
                        data-testid={`webtool-row-${tool}`}
                        sx={{ display: 'grid', gridTemplateColumns: columns, gap: 1.25, alignItems: 'center', py: 0.75, borderTop: 1, borderColor: 'divider' }}
                    >
                        {selected && (
                            <Checkbox
                                size="small"
                                sx={{ p: 0.25 }}
                                checked={selected.includes(tool)}
                                color={following ? 'default' : 'primary'}
                                disabled={disabled}
                                onChange={() => rule?.onChange(toggleRuleTool(rule.value, rule.inherited, tool))}
                                slotProps={{ input: { 'aria-label': TOOL_LABELS[tool] } }}
                            />
                        )}
                        <Typography variant="body2">{TOOL_LABELS[tool]}</Typography>
                        <TextField
                            select
                            size="small"
                            value={backend}
                            disabled={disabled}
                            onChange={(e) => onDraftChange({ ...draft, backends: { ...draft.backends, [tool]: e.target.value } })}
                            slotProps={{
                                select: {
                                    SelectDisplayProps: { 'aria-label': t('webToolRows.sourceFor', { tool: TOOL_LABELS[tool] }) },
                                    renderValue: (value) => BACKEND_LABELS[value as string] ?? (value as string),
                                },
                            }}
                        >
                            {(row?.backends ?? [backend]).map((choice) => (
                                <MenuItem key={choice} value={choice}>
                                    {BACKEND_LABELS[choice] ?? choice}
                                    {keyNeed(choice) && ' '}
                                    {keyNeed(choice) && (
                                        <Typography component="span" variant="caption" color="text.secondary" sx={{ ml: 1 }}>
                                            {t(keyNeed(choice) === 'none' ? 'webToolRows.keyFree' : 'webToolRows.keyOptional')}
                                        </Typography>
                                    )}
                                </MenuItem>
                            ))}
                        </TextField>
                        <TextField
                            size="small"
                            type="password"
                            autoComplete="off"
                            value={edited ?? ''}
                            disabled={disabled || !keyEnv}
                            placeholder={keyPlaceholder(keyEnv)}
                            error={invalid}
                            helperText={invalid ? t('webToolRows.invalidKey') : undefined}
                            onChange={(e) => {
                                const keys = { ...draft.keys };
                                // Clearing what was typed means "unchanged", not "remove".
                                if (e.target.value === '') delete keys[keyEnv];
                                else keys[keyEnv] = e.target.value;
                                onDraftChange({ ...draft, keys });
                            }}
                            slotProps={{
                                htmlInput: { 'aria-label': t('webToolRows.keyFor', { tool: TOOL_LABELS[tool] }) },
                                input: {
                                    endAdornment: savedKey?.set && edited === undefined ? (
                                        <Tooltip title={t('webToolRows.remove')}>
                                            <IconButton
                                                size="small"
                                                edge="end"
                                                disabled={disabled}
                                                aria-label={t('webToolRows.remove')}
                                                onClick={() => onDraftChange({ ...draft, keys: { ...draft.keys, [keyEnv]: '' } })}
                                            >
                                                <Close sx={{ fontSize: 16 }} />
                                            </IconButton>
                                        </Tooltip>
                                    ) : undefined,
                                },
                            }}
                        />
                        {state ? (
                            <Chip
                                size="small"
                                variant="outlined"
                                color={STATE_COLOR[state]}
                                label={t(`webToolRows.state.${state}`)}
                                data-testid={`webtool-state-${tool}`}
                            />
                        ) : <span />}
                        <Button
                            size="small"
                            sx={{ minWidth: 0 }}
                            disabled={disabled || !!testing || invalid || rowState(setup, draft, tool) !== 'ready'}
                            onClick={() => void runTest(tool)}
                        >
                            {testing === tool ? '…' : t('webToolRows.test')}
                        </Button>
                    </Box>
                );
            })}
            {result && (
                <Typography variant="caption" color={result.ok ? 'success.main' : 'error.main'} sx={{ display: 'block', mt: 0.5 }}>
                    {result.ok ? '✓ ' : '✗ '}{result.text}
                </Typography>
            )}
            {(following || (own && rule!.inherited.tools.length > 0)) && (
                <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }} data-testid="webtool-scope">
                    {following
                        ? t('webToolRows.followAgent')
                        : rule!.value.trim() === WEB_TOOL_NONE ? t('webToolRows.ruleNone') : t('webToolRows.ruleOnly')}
                    {own && (
                        <Button size="small" sx={{ ml: 1, py: 0, minWidth: 0 }} disabled={disabled} onClick={() => rule!.onChange('')}>
                            {t('webToolRows.followAgentAgain')}
                        </Button>
                    )}
                </Typography>
            )}
            <WebToolProxyField setup={setup} draft={draft} onDraftChange={onDraftChange} disabled={disabled} />
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
                {rule ? t('webToolRows.sharedNoteRule') : t('webToolRows.sharedNote')}
            </Typography>
        </Box>
    );
}

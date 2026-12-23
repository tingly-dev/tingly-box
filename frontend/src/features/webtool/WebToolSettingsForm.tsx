import { useState } from 'react';
import { Alert, Box, Button, CircularProgress, FormControlLabel, Stack, Switch, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import WebToolRows from './WebToolRows';
import { BACKEND_LABELS, TOOL_LABELS, draftBackend, draftRequest, emptyDraft, keyFreeSources, keyInvalid, rowState, unreadyTools } from './webToolUtils';
import { saveWebToolSetup, useWebToolSetup } from './useWebToolSetup';

/** An agent's Web Tool switch, saved by the same Save as the rows. */
export interface WebToolToggle {
    on: boolean;
    save: (on: boolean) => Promise<void>;
}

/**
 * The shared Web Tool settings without a rule selection: the two rows plus
 * Save. With a toggle (the agent Plugins panel) the switch sits on top and
 * Save applies both; turning it on lists what a tool still needs, inline,
 * and Save waits until every tool can run.
 */
export default function WebToolSettingsForm({ onSaved, toggle }: { onSaved?: () => void; toggle?: WebToolToggle }) {
    const { t } = useTranslation();
    const { setup, setSetup, error: loadError } = useWebToolSetup();
    const [draft, setDraft] = useState(emptyDraft);
    // null = untouched: follow toggle.on, which the panel refreshes on open
    // (another tab may have changed it since the page loaded).
    const [onEdit, setOnEdit] = useState<boolean | null>(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    if (loadError) return <Alert severity="error">{t('webToolRows.loadFailed', { error: loadError })}</Alert>;
    if (!setup) return <CircularProgress size={20} />;
    const request = draftRequest(setup, draft);
    const on = onEdit ?? toggle?.on ?? false;
    const toggleChanged = !!toggle && onEdit !== null && onEdit !== toggle.on;
    const missing = toggle && on ? unreadyTools(setup, draft) : [];
    const missingText = (tool: string) => {
        const backend = draftBackend(setup, draft, tool);
        if (rowState(setup, draft, tool) === 'invalid') {
            return t('webToolRows.missingSource', { tool: TOOL_LABELS[tool] });
        }
        const free = keyFreeSources(setup, tool);
        const params = { tool: TOOL_LABELS[tool], source: BACKEND_LABELS[backend] ?? backend, free: free.join(' / ') };
        return free.length ? t('webToolRows.missingKey', params) : t('webToolRows.missingKeyNoFree', params);
    };
    const save = async () => {
        if (!request && !toggleChanged) return;
        setSaving(true);
        setError('');
        try {
            // Sources and keys first, so the switch never turns on a tool
            // whose new source has not been saved yet.
            if (request) {
                setSetup(await saveWebToolSetup(request));
                setDraft(emptyDraft());
            }
            if (toggleChanged) {
                try {
                    await toggle.save(on);
                } catch (e) {
                    // The sources went through: say only the switch failed, so Save retries just that.
                    throw new Error(request
                        ? t('webToolRows.switchFailed', { error: e instanceof Error ? e.message : String(e) })
                        : (e instanceof Error ? e.message : String(e)));
                }
            }
            onSaved?.();
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setSaving(false);
        }
    };
    return (
        <Stack spacing={1.5}>
            {error && <Alert severity="error">{error}</Alert>}
            {toggle && (
                <Box>
                    <FormControlLabel
                        control={<Switch checked={on} disabled={saving} onChange={(e) => setOnEdit(e.target.checked)} />}
                        label={t('webToolRows.enable')}
                    />
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                        {t('webToolRows.enableHint')}
                    </Typography>
                </Box>
            )}
            {missing.length > 0 && (
                <Alert severity="warning" data-testid="webtool-missing">
                    {missing.map((tool) => <div key={tool}>{missingText(tool)}</div>)}
                </Alert>
            )}
            {/* The rows need ~600px: on a phone only they scroll sideways,
                not the switch, the hint and Save. */}
            <Box sx={{ overflowX: 'auto' }}>
                <WebToolRows setup={setup} draft={draft} onDraftChange={setDraft} disabled={saving} />
            </Box>
            <Button
                variant="contained"
                disabled={saving || (!request && !toggleChanged) || Object.values(draft.keys).some(keyInvalid) || missing.length > 0}
                onClick={() => void save()}
            >
                {toggle ? t('webToolRows.save') : t('mcp.workspace.saveWebtools')}
            </Button>
        </Stack>
    );
}

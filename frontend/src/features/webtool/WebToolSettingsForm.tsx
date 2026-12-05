import { useState } from 'react';
import { Alert, Button, CircularProgress, Stack } from '@mui/material';
import { useTranslation } from 'react-i18next';
import WebToolRows from './WebToolRows';
import { draftRequest, emptyDraft, keyInvalid } from './webToolUtils';
import { saveWebToolSetup, useWebToolSetup } from './useWebToolSetup';

/**
 * The shared Web Tool settings without a rule selection: the two rows plus
 * Save. Used by the Server Tools drawer and the agent Plugins panel.
 */
export default function WebToolSettingsForm({ onSaved }: { onSaved?: () => void }) {
    const { t } = useTranslation();
    const { setup, setSetup, error: loadError } = useWebToolSetup();
    const [draft, setDraft] = useState(emptyDraft);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    if (loadError) return <Alert severity="error">{t('webToolRows.loadFailed', { error: loadError })}</Alert>;
    if (!setup) return <CircularProgress size={20} />;
    const request = draftRequest(setup, draft);
    const save = async () => {
        if (!request) return;
        setSaving(true);
        setError('');
        try {
            setSetup(await saveWebToolSetup(request));
            setDraft(emptyDraft());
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
            <WebToolRows setup={setup} draft={draft} onDraftChange={setDraft} disabled={saving} />
            <Button
                variant="contained"
                disabled={saving || !request || Object.values(draft.keys).some(keyInvalid)}
                onClick={() => void save()}
            >
                {t('mcp.workspace.saveWebtools')}
            </Button>
        </Stack>
    );
}

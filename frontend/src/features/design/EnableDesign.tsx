import { Button, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { useNotify } from '@/hooks/useNotify';
import { api } from '@/services/api';

// Shown at /design while Design is off (it is on by default; System →
// Experimental turns it off): a deep link explains and offers to turn it back
// on. The sidebar lists no Design rows while it is off.
export function EnableDesign() {
    const { t } = useTranslation();
    const { refresh, loading } = useFeatureFlags();
    const notify = useNotify();
    const [busy, setBusy] = useState(false);
    const enable = async () => {
        setBusy(true);
        try {
            const result = await api.setScenarioFlag('_global', 'design', true);
            if (!result.success) throw new Error('Feature update rejected');
            await refresh();
        } catch { notify.error(t('system.experimentalFeatures.enableFailed')); }
        finally { setBusy(false); }
    };
    return <Stack spacing={1} sx={{ m: 'auto', p: 3, alignItems: 'center', textAlign: 'center' }}>
        <Typography variant="h5" sx={{ fontWeight: 600 }}>Tingly-Design</Typography>
        <Typography color="text.secondary">{t('designWorkspace.description')}</Typography>
        <Button disabled={loading || busy} variant="contained" onClick={enable}>{t('designWorkspace.enableOpen')}</Button>
    </Stack>;
}

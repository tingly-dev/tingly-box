import { Button, Stack, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { useNotify } from '@/hooks/useNotify';
import { api } from '@/services/api';

export function EnableDesign({ page = false }: { page?: boolean }) {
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
    const description = t('designWorkspace.description');
    return <Stack direction={page ? 'column' : 'row'} spacing={1} sx={page
        ? { m: 'auto', p: 3, alignItems: 'center', textAlign: 'center' }
        : { pl: 3, pr: 1.5, alignItems: 'center', justifyContent: 'space-between' }}>
        <Tooltip title={page ? '' : description}>
            <Typography variant={page ? 'h5' : 'body2'} sx={{ fontWeight: 600 }}>Tingly-Design</Typography>
        </Tooltip>
        {page && <Typography color="text.secondary">{description}</Typography>}
        <Button disabled={loading || busy} size={page ? 'medium' : 'small'} variant={page ? 'contained' : 'text'} onClick={enable}>
            {t(page ? 'designWorkspace.enableOpen' : 'designWorkspace.enable')}
        </Button>
    </Stack>;
}

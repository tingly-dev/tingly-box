import { useId, useState } from 'react';
import { Dialog, DialogContent, IconButton, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import { Settings } from '@/components/icons';
import WebToolSettingsForm from './WebToolSettingsForm';

/** Opens the shared Web Tool source and token settings in place (agent Plugins panel). */
export default function WebToolSetupButton() {
    const { t } = useTranslation();
    const titleId = useId();
    const [open, setOpen] = useState(false);
    return (
        <>
            <Tooltip title={t('webToolRows.setUp')}>
                <IconButton size="small" aria-label={t('webToolRows.setUp')} onClick={() => setOpen(true)} sx={{ p: 0.25 }}>
                    <Settings fontSize="small" />
                </IconButton>
            </Tooltip>
            <Dialog open={open} onClose={() => setOpen(false)} maxWidth="md" fullWidth aria-labelledby={titleId}>
                <DialogHeader title={t('webToolRows.dialogTitle')} titleId={titleId} closeLabel={t('common.close')} onClose={() => setOpen(false)} />
                <DialogContent>{open && <WebToolSettingsForm onSaved={() => setOpen(false)} />}</DialogContent>
            </Dialog>
        </>
    );
}

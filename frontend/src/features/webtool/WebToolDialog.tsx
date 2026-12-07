import { useId } from 'react';
import { Dialog, DialogContent } from '@mui/material';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import WebToolSettingsForm, { type WebToolToggle } from './WebToolSettingsForm';

/**
 * The agent's Web Tool in one place: the on/off switch with the shared source,
 * token and status rows, applied by one Save (agent Plugins panel).
 */
export default function WebToolDialog({ open, onClose, toggle, onSaved }: {
    open: boolean;
    onClose: () => void;
    toggle: WebToolToggle;
    onSaved?: () => void;
}) {
    const { t } = useTranslation();
    const titleId = useId();
    return (
        <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth aria-labelledby={titleId}>
            <DialogHeader title={t('webToolRows.dialogTitle')} titleId={titleId} closeLabel={t('common.close')} onClose={onClose} />
            <DialogContent>
                {open && <WebToolSettingsForm toggle={toggle} onSaved={() => { onSaved?.(); onClose(); }} />}
            </DialogContent>
        </Dialog>
    );
}

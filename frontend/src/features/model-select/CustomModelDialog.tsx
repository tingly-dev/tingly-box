import { Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField } from '@mui/material';
import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { useModelSelectContext } from './ModelSelectContext';
import { radius } from '@tingly/ui/theme/radius';

export interface CustomModelDialogProps {
    onSave: () => void;
}

export function CustomModelDialog({ onSave }: CustomModelDialogProps) {
    const { customModelDialog, closeCustomModelDialog, updateCustomModelDialogValue } = useModelSelectContext();
    const { t } = useTranslation();
    // A local (Infer) model is looked up on this machine: say what it accepts.
    const isInfer = customModelDialog.provider?.auth_type === 'infer';

    const handleSave = useCallback(() => {
        onSave();
    }, [onSave]);

    const handleCancel = useCallback(() => {
        closeCustomModelDialog();
    }, [closeCustomModelDialog]);

    return (
        <Dialog
            open={customModelDialog.open}
            onClose={handleCancel}
            maxWidth="sm"
            fullWidth
        >
            <DialogTitle>
                {customModelDialog.originalValue ? 'Edit Custom Model' : 'Add Custom Model'}
            </DialogTitle>
            <DialogContent>
                <TextField
                    autoFocus
                    margin="dense"
                    label="Model Name"
                    fullWidth
                    variant="outlined"
                    value={customModelDialog.value}
                    onChange={(e) => updateCustomModelDialogValue(e.target.value)}
                    placeholder={isInfer ? 'Qwen/Qwen3-1.7B-GGUF:Q4_K_M' : 'Enter custom model name...'}
                    helperText={isInfer ? t('infer.custom.help', { defaultValue: 'A model already on this computer: an absolute .gguf path, a name in the Infer models folder, or org/repo[:file or quant] from the Hugging Face cache. Nothing is downloaded.' }) : undefined}
                    sx={{
                        mt: 1,
                        '& .MuiOutlinedInput-root': {
                            borderRadius: radius.card,
                        }
                    }}
                />
            </DialogContent>
            <DialogActions>
                <Button onClick={handleCancel}>
                    Cancel
                </Button>
                <Button
                    onClick={handleSave}
                    variant="contained"
                    disabled={!customModelDialog.value?.trim()}
                >
                    {customModelDialog.originalValue ? 'Update' : 'Add'}
                </Button>
            </DialogActions>
        </Dialog>
    );
}

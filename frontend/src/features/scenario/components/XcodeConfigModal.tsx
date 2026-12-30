import { Box, Dialog, DialogActions, DialogContent, DialogTitle, Button, Typography, Stack } from '@mui/material';
import React from 'react';
import xcodeImage from '@/assets/images/xcode.png';
import { useScenarioPageModal } from '../ScenarioPageContext';
import { CopyUrlKeyButtons } from './config/CopyUrlKeyButtons';
import { InstructionSteps } from './config/InstructionSteps';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { elevation } from '@tingly/ui/theme/elevation';

interface XcodeConfigModalProps {
    open: boolean;
    onClose: () => void;
    baseUrl: string;
    copyToClipboard: (text: string, label: string) => Promise<void>;
}

const XcodeConfigModal: React.FC<XcodeConfigModalProps> = ({
    open,
    onClose,
    baseUrl,
    copyToClipboard,
}) => {
    // Get token from context
    const { token } = useScenarioPageModal();
    return (
        <Dialog
            open={open}
            onClose={onClose}
            maxWidth="sm"
            fullWidth
            slotProps={{
                paper: {
                    sx: {
                        borderRadius: radius.card,
                    }
                }
            }}
        >
            <DialogTitle sx={{ pb: 1 }}>
                <Typography variant="h6" sx={{
                    fontWeight: 600
                }}>
                    Configure Xcode
                </Typography>
            </DialogTitle>
            <DialogContent sx={{ pt: 1 }}>
                <Stack spacing={2}>
                    <InstructionSteps
                        steps={[
                            <><strong>1.</strong> Open <strong>Xcode</strong> → <strong>Settings</strong> → <strong>Intelligence</strong></>,
                            <><strong>2.</strong> Click <strong>Add a Model Provider</strong>, select <strong>Internet-Hosted</strong></>,
                            <><strong>3.</strong> Enter:</>,
                        ]}
                        values={
                            <>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    URL: <strong>{baseUrl}/tingly/xcode</strong>
                                </Typography>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    API Key: <strong>{token.slice(0, 16)}...</strong>
                                </Typography>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    Description: <strong>Tingly Box</strong>
                                </Typography>
                            </>
                        }
                    />

                    <CopyUrlKeyButtons
                        url={`${baseUrl}/tingly/xcode`}
                        token={token}
                        copyToClipboard={copyToClipboard}
                    />
                    <Box
                        component="img"
                        src={xcodeImage}
                        alt="Xcode Intelligence Settings"
                        sx={{
                            width: '100%',
                            borderRadius: radius.card,
                            border: 1,
                            borderColor: 'divider',
                            boxShadow: elevation.floating,
                        }}
                    />
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2, pt: 1 }}>
                <Button onClick={onClose} variant="contained">
                    Done
                </Button>
            </DialogActions>
        </Dialog>
    );
};

export default XcodeConfigModal;

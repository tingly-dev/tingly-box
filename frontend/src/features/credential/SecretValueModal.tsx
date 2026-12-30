import { Box, IconButton, Modal, Stack, Tooltip, Typography } from '@mui/material';
import type { ReactNode } from 'react';
import { Cancel, Check, ContentCopy } from '@/components/icons';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { elevation } from '@tingly/ui/theme/elevation';

interface SecretValueModalProps {
    open: boolean;
    title: ReactNode;
    value: string;
    loading?: boolean;
    loadingLabel?: ReactNode;
    /** A line under the value (e.g. that the reveal was audited). */
    note?: ReactNode;
    copyLabel?: string;
    copiedLabel?: string;
    closeLabel?: string;
    onClose: () => void;
}

/**
 * A revealed secret in full, with Copy and Close: the AI keys table's token
 * view, shared with the System and Tools credential pages.
 */
export function SecretValueModal({
    open,
    title,
    value,
    loading = false,
    loadingLabel = 'Loading…',
    note,
    copyLabel = 'Copy',
    copiedLabel = 'Copied!',
    closeLabel = 'Close',
    onClose,
}: SecretValueModalProps) {
    const { copied, copy } = useCopyFeedback();
    return (
        <Modal open={open} onClose={onClose}>
            <Box
                sx={{
                    position: "absolute",
                    top: "50%",
                    left: "50%",
                    transform: "translate(-50%, -50%)",
                    width: 600,
                    maxWidth: "80vw",
                    bgcolor: "background.paper",
                    boxShadow: elevation.overlay,
                    p: 4,
                    borderRadius: radius.card,
                }}
            >
                <Typography variant="h6" sx={{ mb: 2 }}>{title}</Typography>
                {loading ? (
                    <Box sx={{ mb: 3, textAlign: "center", py: 4 }}>
                        <Typography variant="body2" sx={{ color: "text.secondary" }}>{loadingLabel}</Typography>
                    </Box>
                ) : value ? (
                    <Box sx={{ mb: note ? 1 : 3 }}>
                        <Box
                            sx={{
                                p: 2,
                                bgcolor: "action.hover",
                                borderRadius: radius.row,
                                fontFamily: fontMono,
                                wordBreak: "break-all",
                                border: "1px solid",
                                borderColor: "divider",
                            }}
                        >
                            {value}
                        </Box>
                    </Box>
                ) : null}
                {note && !loading && (
                    <Typography variant="caption" sx={{ display: 'block', color: 'text.secondary', mb: 2 }}>{note}</Typography>
                )}
                <Stack direction="row" spacing={2} sx={{ justifyContent: "flex-end" }}>
                    <Tooltip title={copied ? copiedLabel : copyLabel}>
                        <span>
                            <IconButton
                                aria-label={copyLabel}
                                color="primary"
                                disabled={loading || !value}
                                onClick={() => value && copy(value)}
                            >
                                {copied ? <Check/> : <ContentCopy/>}
                            </IconButton>
                        </span>
                    </Tooltip>
                    <Tooltip title={closeLabel}>
                        <IconButton aria-label={closeLabel} onClick={onClose}>
                            <Cancel/>
                        </IconButton>
                    </Tooltip>
                </Stack>
            </Box>
        </Modal>
    );
}

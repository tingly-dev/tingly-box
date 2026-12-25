import type { ReactNode } from 'react';
import { Alert, Box, Button, Typography } from '@mui/material';
import { CheckCircle as CheckCircleIcon, ContentCopy as ContentCopyIcon } from '@/components/icons';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

// Shared shape for the "just reset — here's your one-time full value" banner,
// shown for either token after a successful reset.
export const TokenResetSuccessAlert = ({
    title,
    message,
    token,
    copiedTooltip,
    onCopy,
    acknowledgeLabel,
    onAcknowledge,
    copyLabel,
    copiedLabel,
}: {
    title: ReactNode;
    message: ReactNode;
    token: string;
    copiedTooltip: boolean;
    onCopy: () => void;
    acknowledgeLabel: ReactNode;
    onAcknowledge: () => void;
    copyLabel: ReactNode;
    copiedLabel: ReactNode;
}) => (
    <Alert severity="success" icon={<CheckCircleIcon />}>
        <Typography variant="body2" sx={{ fontWeight: 500 }}>
            {title}
        </Typography>
        <Typography variant="body2" sx={{ mt: 0.5 }}>
            {message}
        </Typography>
        <Box
            sx={{
                mt: 1.5,
                p: 1,
                bgcolor: 'action.hover',
                borderRadius: radius.row,
                fontFamily: fontMono,
                fontSize: fontSizes.base,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 1,
            }}
        >
            <Typography
                variant="body2"
                sx={{
                    fontFamily: fontMono,
                    wordBreak: 'break-all',
                    flex: 1,
                }}
            >
                {token}
            </Typography>
            <Button size="small" startIcon={<ContentCopyIcon />} onClick={onCopy}>
                {copiedTooltip ? copiedLabel : copyLabel}
            </Button>
        </Box>
        <Button size="small" variant="contained" onClick={onAcknowledge} sx={{ mt: 1.5 }}>
            {acknowledgeLabel}
        </Button>
    </Alert>
);


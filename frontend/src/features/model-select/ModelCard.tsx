import { CheckCircle } from '@/components/icons';
import { Box, Card, CardContent, CircularProgress, Tooltip, Typography } from '@mui/material';
import { alpha } from '@mui/material/styles';
import type { Theme } from '@mui/material/styles';
import type { Provider } from '@/types/provider';
import { ModelTestTrigger } from '@/features/probe/ModelTestTrigger';
import { ModelTestStatusBadge } from '@/features/probe/ModelTestStatusBadge';
import { ProbeDialog } from '@/features/probe/ProbeDialog';
import { useModelTestProbe } from '@/features/probe/useModelTestProbe';
import { ControlBar } from './ControlBar';
import { ModelCopyButton } from './ModelCopyButton';
import { getModelCardActiveColor, getModelCardStateStyles, modelCardTransition, PHONE_ROW_MIN_HEIGHT, phoneRowCheckSx, phoneRowContentSx } from './cardStyles';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface ModelCardProps {
    model: string;
    // Provider this model belongs to — needed to run an in-place test probe.
    provider: Provider;
    isSelected: boolean;
    onClick: () => void;
    variant?: 'standard' | 'starred';
    gridColumns?: number;
    loading?: boolean;
    showNewBadge?: boolean;
    description?: string; // Model description from API
}

export default function ModelCard({
    model,
    provider,
    isSelected,
    onClick,
    variant = 'standard',
    gridColumns,
    loading = false,
    showNewBadge = false,
    description,
}: ModelCardProps) {
    const probe = useModelTestProbe();
    const phone = usePhoneShell();

    const getCardStyles = () => {
        const baseStyles = {
            width: '100%',
            ...(phone ? { minHeight: PHONE_ROW_MIN_HEIGHT } : { height: 60 }),
            border: 1,
            borderRadius: radius.row,
            cursor: loading ? 'wait' : 'pointer',
            transition: modelCardTransition,
            position: 'relative' as const,
            outline: 'none',
            overflow: 'visible',
            '& .control-bar': {
                opacity: phone ? 1 : 0,
            },
            '&:hover .control-bar': {
                opacity: loading ? 0 : 1,
            },
        };

        if (variant === 'starred') {
            return (theme: Theme) => ({
                ...baseStyles,
                ...(isSelected
                    ? getModelCardStateStyles(theme, true)
                    : {
                        borderColor: theme.palette.warning.main,
                        backgroundColor: alpha(theme.palette.warning.main, theme.palette.mode === 'dark' ? 0.14 : 0.08),
                        boxShadow: 'none',
                        transform: 'translateY(0)',
                    }),
                ...(loading ? {} : {
                    '&:hover': {
                        ...(isSelected
                            ? getModelCardStateStyles(theme, true)
                            : getModelCardStateStyles(theme, false)['&:hover']),
                        transform: 'translateY(-1px)',
                    },
                }),
            });
        }

        return (theme: Theme) => ({
            ...baseStyles,
            ...(loading
                ? {
                    borderColor: theme.palette.divider,
                    backgroundColor: theme.palette.background.paper,
                    boxShadow: 'none',
                    transform: 'translateY(0)',
                }
                : getModelCardStateStyles(theme, isSelected)),
        });
    };

    return (
        <>
        <Card sx={getCardStyles()} onClick={loading ? undefined : onClick}>
            <CardContent sx={{
                py: 1,
                // When a corner mark is shown (NEW top-left, selected check
                // top-right, test status bottom-left), keep room for it on both
                // sides so a long centred name wraps before reaching it.
                px: (isSelected || showNewBadge || probe.result) ? 2.5 : 1,
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                height: '100%',
                gap: 0.5,
                '&:last-child': {
                    pb: 1,
                },
                ...(phone && phoneRowContentSx(2)),
            }}>
                {loading ? (
                    <CircularProgress size={20} />
                ) : (
                    <>
                        <Tooltip title={phone ? '' : model} arrow disableInteractive>
                            <Typography
                                variant="body2"
                                sx={{
                                    fontWeight: 500,
                                    fontSize: fontSizes.md,
                                    lineHeight: 1.2,
                                    display: '-webkit-box',
                                    WebkitLineClamp: 3,
                                    WebkitBoxOrient: 'vertical',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    wordBreak: 'break-word',
                                    textAlign: phone ? 'left' : 'center',
                                    width: '100%',
                                }}
                            >
                                {model}
                            </Typography>
                        </Tooltip>
                        {description && (
                            <Typography
                                variant="caption"
                                sx={{
                                    fontSize: fontSizes.micro,
                                    lineHeight: 1.1,
                                    color: 'text.secondary',
                                    textAlign: phone ? 'left' : 'center',
                                    display: '-webkit-box',
                                    WebkitLineClamp: 2,
                                    WebkitBoxOrient: 'vertical',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    width: '100%',
                                }}
                            >
                                {description}
                            </Typography>
                        )}
                    </>
                )}
                {isSelected && !loading && (
                    <CheckCircle
                        sx={{
                            position: 'absolute',
                            top: 4,
                            right: 4,
                            fontSize: iconSize.sm,
                            color: (theme) => getModelCardActiveColor(theme),
                            ...(phone && phoneRowCheckSx),
                        }}
                    />
                )}
                {showNewBadge && !loading && (
                    <Box
                        sx={{
                            position: 'absolute',
                            top: 4,
                            left: 4,
                            bgcolor: 'success.main',
                            color: 'success.contrastText',
                            fontSize: fontSizes.micro,
                            px: 0.5,
                            py: 0.25,
                            borderRadius: radius.row,
                            fontWeight: 600,
                        }}
                    >
                        NEW
                    </Box>
                )}
                {!loading && (
                    <ControlBar>
                        <ModelCopyButton model={model} />
                        <ModelTestTrigger onOpen={probe.openDialog} />
                    </ControlBar>
                )}
                {!loading && probe.result && (
                    <ModelTestStatusBadge result={probe.result} onOpen={probe.openDialog} />
                )}
            </CardContent>
        </Card>
        <ProbeDialog
            open={probe.dialogOpen}
            onClose={probe.closeDialog}
            targetType="provider"
            targetId={provider.uuid}
            targetName={provider.name}
            model={model}
            provider={provider}
            initialResult={probe.result ?? undefined}
            onResult={probe.setResult}
        />
        </>
    );
}

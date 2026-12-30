import { CheckCircle, Delete as DeleteIcon, Edit as EditIcon } from '@/components/icons';
import { Box, Card, CircularProgress, IconButton, Tooltip, Typography, alpha } from '@mui/material';
import type { Theme } from '@mui/material/styles';
import React, { useState } from 'react';
import type { Provider } from '@/types/provider';
import { ModelTestTrigger } from '@/features/probe/ModelTestTrigger';
import { ModelTestStatusBadge } from '@/features/probe/ModelTestStatusBadge';
import { ProbeDialog } from '@/features/probe/ProbeDialog';
import { useModelTestProbe } from '@/features/probe/useModelTestProbe';
import { ControlBar } from './ControlBar';
import { ModelCopyButton } from './ModelCopyButton';
import { getModelCardActiveColor, getModelCardStateStyles, modelCardTransition, PHONE_ROW_MIN_HEIGHT, phoneRowCheckSx, phoneRowContentSx } from './cardStyles';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import ConfirmPopover from '@tingly/ui/components/ConfirmPopover';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';

interface CustomModelCardProps {
    model: string;
    provider: Provider;
    isSelected: boolean;
    onEdit: () => void;
    onDelete: () => void;
    onSelect: () => void;
    variant: 'localStorage' | 'backend' | 'selected';
    loading?: boolean;
    /** A second line under the name, as on ModelCard (e.g. a local model's state). */
    description?: string;
}

export default function CustomModelCard({
    model,
    provider,
    isSelected,
    onEdit,
    onDelete,
    onSelect,
    variant,
    loading = false,
    description,
}: CustomModelCardProps) {
    const [deleteAnchor, setDeleteAnchor] = useState<HTMLElement | null>(null);
    const probe = useModelTestProbe();
    const phone = usePhoneShell();

    const handleCardClick = () => {
        if (!loading) {
            onSelect();
        }
    };

    const handleEditClick = (e: React.MouseEvent) => {
        e.stopPropagation();
        onEdit();
    };

    const handleDeleteClick = (e: React.MouseEvent) => {
        e.stopPropagation();
        // Show confirmation dialog if model is selected, otherwise delete directly
        if (isSelected) {
            setDeleteAnchor(e.currentTarget as HTMLElement);
        } else {
            onDelete();
        }
    };

    const handleConfirmDelete = () => {
        setDeleteAnchor(null);
        onDelete();
    };

    const handleCancelDelete = () => {
        setDeleteAnchor(null);
    };

    return (
        <>
            <Card
                sx={(theme: Theme) => ({
                    width: '100%',
                    ...(phone ? { minHeight: PHONE_ROW_MIN_HEIGHT } : { height: 60 }),
                    border: 1,
                    borderRadius: radius.row,
                    cursor: loading ? 'wait' : 'pointer',
                    transition: modelCardTransition,
                    position: 'relative',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    overflow: 'hidden',
                    ...(loading
                        ? {
                            borderColor: theme.palette.divider,
                            backgroundColor: theme.palette.background.paper,
                            boxShadow: 'none',
                            transform: 'translateY(0)',
                        }
                        : getModelCardStateStyles(theme, isSelected || variant === 'selected')),
                    '& .control-bar': {
                        opacity: phone ? 1 : 0,
                    },
                    '&:hover .control-bar': {
                        opacity: 1,
                    },
                })}
                onClick={handleCardClick}
            >
                {/* Main content area */}
                <Box sx={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    // Room for the corner marks (custom triangle top-left,
                    // selected check top-right) so a long name wraps first.
                    px: 2.5,
                    width: '100%',
                    height: '100%',
                    zIndex: 1,
                    ...(phone && { ...phoneRowContentSx(4), justifyContent: 'flex-start', alignItems: 'center' }),
                }}>
                    {loading ? (
                        <CircularProgress size={20} />
                    ) : (
                        <Box sx={{ display: 'flex', flexDirection: 'column', alignItems: phone ? 'flex-start' : 'center', maxWidth: '100%' }}>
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
                                    maxWidth: '100%',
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
                                    maxWidth: '100%',
                                }}
                            >
                                {description}
                            </Typography>
                        )}
                        </Box>
                    )}
                </Box>

                {/* Selected indicator */}
                {isSelected && !loading && (
                    <CheckCircle
                        sx={{
                            position: 'absolute',
                            top: 4,
                            right: 4,
                            fontSize: iconSize.sm,
                            zIndex: 2,
                            color: (theme) => getModelCardActiveColor(theme),
                            ...(phone && phoneRowCheckSx),
                        }}
                    />
                )}

                {/* Triangle badge in top-left corner — "category" info, alongside the
                    NEW badge standard ModelCard shows in the same corner. */}
                {!loading && (
                    <Tooltip title="Custom model" arrow>
                        <Box
                            sx={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: 20,
                                height: 20,
                                backgroundColor: 'primary.main',
                                clipPath: 'polygon(0 0, 100% 0, 0 100%)',
                                cursor: 'help',
                            }}
                        />
                    </Tooltip>
                )}

                {/* Test status — persistent once a result exists, unlike the
                    hover-only actions corner below. */}
                {!loading && probe.result && (
                    <ModelTestStatusBadge result={probe.result} onOpen={probe.openDialog} />
                )}

                {/* Control bar - visible on hover */}
                {!loading && (
                    <ControlBar>
                        <ModelCopyButton model={model} />
                        <ModelTestTrigger onOpen={probe.openDialog} />
                        <IconButton
                            size="small"
                            onClick={handleEditClick}
                            sx={{
                                p: iconButtonPadding.inline,
                                color: 'text.secondary',
                                '&:hover': {
                                    backgroundColor: 'action.hover',
                                    color: 'primary.main',
                                }
                            }}
                            title="Edit custom model"
                        >
                            <EditIcon sx={{ fontSize: iconSize.xs }} />
                        </IconButton>
                        <IconButton
                            size="small"
                            onClick={handleDeleteClick}
                            sx={{
                                p: iconButtonPadding.inline,
                                color: 'text.secondary',
                                '&:hover': {
                                    backgroundColor: (theme) => alpha(theme.palette.error.main, 0.08),
                                    color: 'error.main',
                                }
                            }}
                            title="Delete custom model"
                        >
                            <DeleteIcon sx={{ fontSize: iconSize.xs }} />
                        </IconButton>
                    </ControlBar>
                )}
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
            <ConfirmPopover
                anchorEl={deleteAnchor}
                onClose={handleCancelDelete}
                onConfirm={handleConfirmDelete}
                confirmColor="error"
                confirmLabel="Delete"
                title="Delete Custom Model?"
                description={
                    <>
                        Are you sure you want to delete the custom model <strong>"{model}"</strong>?
                        {isSelected && " The selection will be cleared after deletion."}
                    </>
                }
            />
        </>
    );
}

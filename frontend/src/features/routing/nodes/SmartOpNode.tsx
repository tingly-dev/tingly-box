import { Delete as DeleteIcon, KeyboardArrowUp, KeyboardArrowDown } from '@/components/icons';
import {
    Box,
    Divider,
    IconButton,
    ListItemIcon,
    ListItemText,
    Menu,
    MenuItem,
    Stack,
    Typography,
} from '@mui/material';
import NodeTooltip from '@/components/graph/NodeTooltip';
import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { SmartRouting, SmartOp } from '../RoutingGraphTypes';
import { formatTimeRange } from '../rule-card/timeRange';
import {
    NODE_LAYER_STYLES,
    StyledSmartNodePrimary,
    StyledSmartNodeWrapper,
} from '@/components/graph/styles';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';

export interface SmartNodeProps {
    smartRouting: SmartRouting;
    index?: number;
    active: boolean;
    onEdit: (opUuid?: string) => void;
    onDelete: () => void;
    onMoveUp?: () => void;
    onMoveDown?: () => void;
}

const opValue = (op: SmartOp): string =>
    op.meta?.type === 'time_range' ? formatTimeRange(op.value) || op.value : op.value;

// Full tooltip text for a single op.
const opTooltip = (op: SmartOp): string => {
    const value = opValue(op);
    const val = value ? `: ${value}` : '';
    return `${op.position} · ${op.operation}${val}`;
};

export const SmartOpNode: React.FC<SmartNodeProps> = ({
    smartRouting,
    index,
    active,
    onEdit,
    onDelete,
    onMoveUp,
    onMoveDown,
}) => {
    const { t } = useTranslation();
    const [anchorEl, setAnchorEl] = useState<null | HTMLElement>(null);
    const menuOpen = Boolean(anchorEl);
    const ops: SmartOp[] = smartRouting.ops ?? [];

    const handleDeleteClick = (e: React.MouseEvent<HTMLElement>) => {
        e.stopPropagation();
        setAnchorEl(e.currentTarget);
    };

    const handleMenuClose = () => setAnchorEl(null);

    const handleConfirmDelete = () => {
        handleMenuClose();
        onDelete();
    };

    return (
        <StyledSmartNodeWrapper>
            <StyledSmartNodePrimary active={active} onClick={() => onEdit()}>

                {/* ── Header ── */}
                <Stack
                    direction="row"
                    sx={{
                        alignItems: "center",
                        gap: 0.5,
                        width: '100%',
                        flexShrink: 0
                    }}>
                    {/* Inline index badge */}
                    {index !== undefined && (
                        <Box
                            sx={{
                                width: 18,
                                height: 18,
                                borderRadius: '50%',
                                backgroundColor: 'primary.main',
                                color: 'primary.contrastText',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                fontSize: fontSizes.micro,
                                fontWeight: 600,
                                flexShrink: 0,
                                lineHeight: 1,
                            }}
                        >
                            {index + 1}
                        </Box>
                    )}

                    <Typography
                        sx={{
                            fontSize: fontSizes.micro,
                            fontWeight: 600,
                            color: 'text.secondary',
                            flexGrow: 1,
                            lineHeight: 1,
                            letterSpacing: '0.04em',
                        }}
                    >
                        IF
                    </Typography>

                    {/* Action buttons — revealed on hover via .action-buttons class */}
                    <Stack
                        direction="row"
                        className="action-buttons"
                        sx={{ opacity: 0, transition: transition('opacity'), gap: 0.25 }}
                        onClick={(e) => e.stopPropagation()}
                    >
                        {onMoveUp && (
                            <NodeTooltip title={t('common.moveUp', { defaultValue: 'Move up' })} placement="top">
                                <IconButton
                                    size="small"
                                    onClick={(e) => { e.stopPropagation(); onMoveUp(); }}
                                    sx={{ p: iconButtonPadding.inline, backgroundColor: 'background.paper' }}
                                    aria-label="Move smart rule up"
                                >
                                    <KeyboardArrowUp sx={{ fontSize: iconSize.xs }} />
                                </IconButton>
                            </NodeTooltip>
                        )}
                        {onMoveDown && (
                            <NodeTooltip title={t('common.moveDown', { defaultValue: 'Move down' })} placement="top">
                                <IconButton
                                    size="small"
                                    onClick={(e) => { e.stopPropagation(); onMoveDown(); }}
                                    sx={{ p: iconButtonPadding.inline, backgroundColor: 'background.paper' }}
                                    aria-label="Move smart rule down"
                                >
                                    <KeyboardArrowDown sx={{ fontSize: iconSize.xs }} />
                                </IconButton>
                            </NodeTooltip>
                        )}
                        <NodeTooltip title={t('rule.smart.deleteTooltip')} placement="top">
                            <IconButton
                                size="small"
                                onClick={handleDeleteClick}
                                sx={{ p: iconButtonPadding.inline, backgroundColor: 'background.paper' }}
                                aria-label={t('rule.smart.deleteTooltip')}
                            >
                                <DeleteIcon sx={{ fontSize: iconSize.xs }} />
                            </IconButton>
                        </NodeTooltip>
                    </Stack>
                </Stack>

                <Divider sx={{ width: '100%', my: 0.5 }} />

                {/* ── Body ── */}
                {ops.length === 0 ? (
                    /* Unconditional — no conditions means this branch always fires */
                    (<Box
                        sx={{
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            flexGrow: 1,
                            py: 0.5,
                        }}
                    >
                        <Typography
                            sx={{
                                fontSize: fontSizes.micro,
                                color: 'text.disabled',
                                fontStyle: 'italic',
                                textAlign: 'center',
                                lineHeight: 1.3,
                            }}
                        >
                            {t('rule.smart.unconditional', { defaultValue: 'Unconditional, ignore' })}
                        </Typography>
                    </Box>)
                ) : (
                    <Stack
                        sx={{
                            gap: 0.5,
                            width: '100%'
                        }}>
                        {ops.map((op) => (
                            <NodeTooltip key={op.uuid} title={opTooltip(op)} placement="right">
                                <Box
                                    onClick={(e) => { e.stopPropagation(); onEdit(op.uuid); }}
                                    sx={{
                                        width: '100%',
                                        cursor: 'pointer',
                                        px: 0.75,
                                        py: 0.25,
                                        borderRadius: radius.chip,
                                        border: '1px solid',
                                        borderColor: 'transparent',
                                        backgroundColor: 'action.hover',
                                        display: 'flex',
                                        flexWrap: 'wrap',
                                        alignItems: 'center',
                                        columnGap: 0.5,
                                        rowGap: 0.25,
                                        overflow: 'hidden',
                                        minHeight: 34,
                                    }}
                                >
                                    {/* position — primary label */}
                                    <Typography
                                        variant="body2"
                                        component="span"
                                        sx={{
                                            ...NODE_LAYER_STYLES.typography,
                                            fontSize: fontSizes.sm,
                                            fontWeight: 500,
                                            color: 'text.secondary',
                                            width: '100%',
                                        }}
                                    >
                                        {op.position}
                                    </Typography>

                                    {/* operation */}
                                    <Typography
                                        variant="body2"
                                        component="span"
                                        sx={{
                                            ...NODE_LAYER_STYLES.typography,
                                            fontSize: fontSizes.sm,
                                            fontWeight: 400,
                                            color: 'text.secondary',
                                            flexShrink: 0,
                                        }}
                                    >
                                        · {op.operation}
                                    </Typography>

                                    {op.value && (
                                        <Typography
                                            variant="body2"
                                            component="span"
                                            sx={{
                                                ...NODE_LAYER_STYLES.typography,
                                                fontSize: fontSizes.sm,
                                                fontWeight: 400,
                                                color: 'text.secondary',
                                                overflow: 'hidden',
                                                textOverflow: 'ellipsis',
                                                whiteSpace: 'nowrap',
                                                flexGrow: 1,
                                            }}
                                        >
                                            : {opValue(op)}
                                        </Typography>
                                    )}
                                </Box>
                            </NodeTooltip>
                        ))}
                    </Stack>
                )}
            </StyledSmartNodePrimary>
            {/* Delete confirmation menu */}
            <Menu
                anchorEl={anchorEl}
                open={menuOpen}
                onClose={handleMenuClose}
                onClick={(e) => e.stopPropagation()}
                transformOrigin={{ horizontal: 'right', vertical: 'top' }}
                anchorOrigin={{ horizontal: 'right', vertical: 'bottom' }}
            >
                <MenuItem onClick={handleConfirmDelete} disabled={!active}>
                    <ListItemIcon>
                        <DeleteIcon />
                    </ListItemIcon>
                    <ListItemText>{t('rule.menu.deleteSmartRule')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={handleMenuClose} sx={{ color: 'text.secondary' }}>
                    <ListItemText>{t('common.cancel')}</ListItemText>
                </MenuItem>
            </Menu>
        </StyledSmartNodeWrapper>
    );
};

export default SmartOpNode;

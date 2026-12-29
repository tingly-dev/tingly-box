import {
    Add as AddIcon,
    Close as CloseIcon,
} from '@/components/icons';
import {
    Box,
    Typography,
} from '@mui/material';
import { styled } from '@mui/material/styles';
import React from 'react';
import { useTranslation } from 'react-i18next';
import NodeTooltip from '@/components/graph/NodeTooltip';
import { getRouteGraphBorderColor, graphNodeBaseHoverStyles, graphNodeHoverStyles, nodeSpotlightSx, ROUTE_GRAPH_QUIET_CLASS, SMALL_NODE_STYLES, SMART_NODE_STYLES } from '@/components/graph/styles';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { iconSize } from '@tingly/ui/theme/iconSize';

const { node } = { node: SMALL_NODE_STYLES };

// Quick Start "Select a Model" fires this so we can point users at the exact
// click targets instead of just scrolling near them — both the "+ Add model"
// node and existing service cards (which can be edited) light up.
export const SPOTLIGHT_ADD_MODEL_EVENT = 'tb:spotlight-add-model';

/**
 * Returns true for a few seconds after a spotlight is requested, so a node can
 * pulse to draw attention. Only arms while `active` (no point spotlighting a
 * disabled target). Auto-clears, and re-triggers cleanly if fired again.
 */
export const useAddModelSpotlight = (active: boolean): boolean => {
    const [spotlight, setSpotlight] = React.useState(false);
    React.useEffect(() => {
        if (!active) return;
        const onSpotlight = () => {
            setSpotlight(false);
            requestAnimationFrame(() => setSpotlight(true));
        };
        window.addEventListener(SPOTLIGHT_ADD_MODEL_EVENT, onSpotlight);
        return () => window.removeEventListener(SPOTLIGHT_ADD_MODEL_EVENT, onSpotlight);
    }, [active]);
    React.useEffect(() => {
        if (!spotlight) return;
        const timer = window.setTimeout(() => setSpotlight(false), 4400);
        return () => window.clearTimeout(timer);
    }, [spotlight]);
    return spotlight;
};

// ActionAddNode Container
const StyledAddProviderNode = styled(Box, {
    shouldForwardProp: (prop) => prop !== 'active' && prop !== 'warning' && prop !== 'spotlight' && prop !== 'wide' && prop !== 'widthOverride',
})<{ active: boolean; warning?: boolean; spotlight?: boolean; wide?: boolean; widthOverride?: number }>(({ active, warning, spotlight, wide, widthOverride, theme }) => ({
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    padding: node.padding,
    borderRadius: theme.shape.borderRadius,
    border: '1px dashed',
    borderColor: getRouteGraphBorderColor(theme),
    backgroundColor: 'background.paper',
    width: wide ? (widthOverride ?? SMART_NODE_STYLES.width) : node.width,
    height: wide ? 34 : node.height,
    boxSizing: 'border-box',
    transition: 'border-color 0.16s ease, background-color 0.16s ease, opacity 0.16s ease, box-shadow 0.18s ease, transform 0.18s ease',
    cursor: active ? 'pointer' : 'default',
    opacity: active ? 1 : 0.5,
    ...graphNodeBaseHoverStyles,
    // Keyboard focus gets the hover look (the base styles drop the outline).
    '&:is(:hover, :focus-visible)': active ? {
        ...graphNodeHoverStyles(theme),
        borderStyle: 'solid',
    } : {},
    // Spotlight: mirror the hover look and pulse a ring so the node is
    // unmistakable when guidance sends the user here.
    ...(spotlight && active ? { borderStyle: 'solid', ...nodeSpotlightSx(theme) } : {}),
}));

export interface AddProviderNodeProps {
    active: boolean;
    warning?: boolean;
    onAdd: () => void;
    tooltip?: React.ReactNode;
    /** Names something other than a model (e.g. "Add condition"). Draws the
     * node as a one-line bar as wide as a condition node. */
    label?: string;
    /** Label variant only: a close (x) instead of a plus, for a node that turns something off. */
    icon?: 'add' | 'close';
    /** Label variant only: node width, default as wide as a condition node. */
    width?: number;
    /** Node variant only: the words under the plus, when the node adds
     * something more specific than a model (e.g. "Load balance"). */
    caption?: string;
    /** Transparent (its place kept) until the rule is hovered or focused
     * (ROUTE_GRAPH_QUIET_CLASS). Off for a node that is the only thing in its
     * place, e.g. an empty tier, or one inside an already-quiet row. */
    quiet?: boolean;
}

export const ActionAddNode: React.FC<AddProviderNodeProps> = ({
    active,
    warning = false,
    onAdd,
    tooltip,
    label,
    icon = 'add',
    width,
    caption,
    quiet = true,
}) => {
    const { t } = useTranslation();
    // Pulse when guidance (Quick Start → "Select a Model") points the user here.
    const spotlight = useAddModelSpotlight(active && !label);
    const name = label ?? caption ?? t('rule.nodes.addModel', { defaultValue: 'Add model' });

    return (
        <NodeTooltip title={tooltip ?? label ?? t('rule.nodes.addModel', { defaultValue: 'Add model' })} placement="top">
            <StyledAddProviderNode
                // A warning (nothing to route yet) or a spotlight must be seen at rest.
                className={quiet && !warning && !spotlight ? ROUTE_GRAPH_QUIET_CLASS : undefined}
                active={active}
                warning={warning}
                spotlight={spotlight}
                wide={!!label}
                widthOverride={width}
                onClick={active ? onAdd : undefined}
                role="button"
                aria-label={name}
                aria-disabled={!active || undefined}
                tabIndex={active ? 0 : -1}
                onKeyDown={active ? (e: React.KeyboardEvent) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        onAdd();
                    }
                } : undefined}
            >
                {/* Quiet until hovered, so once shown the words need not be dimmed too. */}
                {label ? (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, color: 'text.primary' }}>
                        {icon === 'close' ? <CloseIcon sx={{ fontSize: iconSize.sm }} /> : <AddIcon sx={{ fontSize: iconSize.sm }} />}
                        <Typography variant="caption" sx={{ color: 'inherit', fontSize: fontSizes.micro, lineHeight: 1 }}>{label}</Typography>
                    </Box>
                ) : (<>
                <AddIcon sx={{ fontSize: 24, color: 'text.primary' }} />
                <Typography
                    variant="caption"
                    sx={{
                        color: "text.primary",
                        textAlign: "center",
                        fontSize: fontSizes.micro,
                        lineHeight: 1.1
                    }}>
                    {name}
                </Typography></>)}
            </StyledAddProviderNode>
        </NodeTooltip>
    );
};

export default ActionAddNode;

import {entityText, shortId} from '@tingly/ui';
import {Box, styled} from '@mui/material';
import {
    SMALL_NODE_STYLES,
    BOT_NODE_STYLES,
    NODE_LAYER_STYLES,
    getRouteGraphBorderColor,
    graphNodeBaseHoverStyles,
    graphNodeHoverStyles,
} from '@/components/graph/styles';
import NodeTag from '@/components/graph/NodeTag';
import NodeTooltip from '@/components/graph/NodeTooltip';
import type {BotSettings} from '@/types/bot';
import {useMemo} from 'react';
import {useTranslation} from 'react-i18next';
import {PLATFORM_BRAND_ICONS, platformDisplayName} from '@/constants/platformGuides';
import { fontSizes } from '@tingly/ui/theme/fonts';

interface ImBotNodeProps {
    imbot: BotSettings;
    active?: boolean;
    onClick?: () => void;
    /**
     * 'full' (default): bot name + platform tag — for graphs with no other
     * place naming the bot.
     * 'platform': just the platform's icon and name — for a graph drawn
     * inside a card whose header already names the bot (Remote Control),
     * where repeating the name only adds a truncated second copy.
     */
    variant?: 'full' | 'platform';
}

// ImBotNode is the bot channel the notify API drives — sized to the same
// 100×76 footprint as PlatformNode so the two read as siblings in the notify
// graph, but text-based: the bot name (top) and the platform as a tag on the
// bottom row, matching the NodeTag type tag the other nodes carry. Name + UUID
// repeat in the tooltip.
const StyledImBotNode = styled(Box, {
    shouldForwardProp: (prop) => prop !== 'active' && prop !== 'clickable',
})<{ active?: boolean; clickable?: boolean }>(({active = true, clickable = false, theme}) => ({
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    padding: SMALL_NODE_STYLES.padding,
    borderRadius: theme.shape.borderRadius,
    border: '1px solid',
    borderColor: getRouteGraphBorderColor(theme),
    backgroundColor: theme.palette.background.paper,
    width: SMALL_NODE_STYLES.width,
    height: BOT_NODE_STYLES.height, // row-aligned with the other notify-graph nodes
    transition: 'border-color 0.16s ease, background-color 0.16s ease, box-shadow 0.18s ease, transform 0.18s ease',
    position: 'relative',
    opacity: active ? 1 : 0.6,
    cursor: clickable ? 'pointer' : 'default',
    ...graphNodeBaseHoverStyles,
    ...(clickable && {'&:hover': graphNodeHoverStyles(theme)}),
}));

const ImBotNode: React.FC<ImBotNodeProps> = ({imbot, active = true, onClick, variant = 'full'}) => {
    const {t} = useTranslation();
    const clickable = !!onClick && active;
    // platformDisplayName builds every platform's guide to read one name, so
    // memoize it rather than paying that on every graph re-render.
    const platformLabel = useMemo(() => platformDisplayName(imbot.platform, t), [imbot.platform, t]);
    // No alias: the (short) id takes the name's place instead of a hard-coded "Bot".
    const name = imbot.name || (imbot.uuid ? shortId('bot', imbot.uuid).text : platformLabel);
    const BrandIcon = PLATFORM_BRAND_ICONS[imbot.platform || ''];
    const labelSx = {
        ...NODE_LAYER_STYLES.typography,
        fontSize: fontSizes.sm,
        color: active ? 'text.primary' : 'text.disabled',
        overflow: 'hidden',
        textOverflow: 'ellipsis',
        whiteSpace: 'nowrap',
        maxWidth: '100%',
    } as const;

    return (
        <NodeTooltip
            title={
                <>
                    <Box component="span" sx={{fontWeight: 600}}>
                        {entityText({platform: platformLabel, alias: imbot.name, id: imbot.uuid ?? ''}, {kind: 'bot', shorten: false})}
                    </Box>
                    {imbot.uuid && (
                        <>
                            <br/>
                            <Box component="span" sx={{fontSize: fontSizes.micro}}>
                                {t('nodes.imBotUUID', {defaultValue: 'Bot UUID'})}: {imbot.uuid}
                            </Box>
                        </>
                    )}
                </>
            }
            placement="top"
        >
            <StyledImBotNode active={active} clickable={clickable} onClick={onClick} sx={variant === 'platform' ? {gap: 0.75} : undefined}>
                {variant === 'platform' ? (
                    <>
                        {BrandIcon && <BrandIcon size={24} grayscale={!active}/>}
                        <Box component="span" sx={labelSx}>{platformLabel}</Box>
                    </>
                ) : (
                    <>
                        {/* Top - bot name (the identity the notify API targets) */}
                        <Box sx={NODE_LAYER_STYLES.topLayer}>
                            <Box component="span" sx={{...labelSx, textAlign: 'center', lineHeight: 1.1}}>
                                {name}
                            </Box>
                        </Box>

                        <Box sx={{width: '70%', borderTop: '1px solid', borderColor: 'divider', my: 0.25}}/>

                        {/* Bottom - platform tag (the channel this bot runs on),
                            matching the NodeTag the sibling nodes carry on the
                            bottom row) */}
                        <Box sx={NODE_LAYER_STYLES.bottomLayer}>
                            <NodeTag label={platformLabel} active={active}/>
                        </Box>
                    </>
                )}
            </StyledImBotNode>
        </NodeTooltip>
    );
};

export default ImBotNode;

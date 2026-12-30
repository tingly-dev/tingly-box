import { Box, ButtonBase, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { IconArrowUpRight, IconPlus } from '@tabler/icons-react';
import { getProjectKindInfo } from '@tingly-dev/tingly-design/kinds';
import { tablerMui } from '@/components/icons';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import { kinds, type Kind } from '@/services/designProjects';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';
import { fontSizes } from '@tingly/ui/theme/fonts';
import inspiration from './inspiration.webp';
import { transition } from '@tingly/ui/theme/motion';
import { grid } from '@tingly/ui/theme/responsive';
import { imageStart } from '../imageTokens';
import { textRole } from '@tingly/ui/theme/text';

const Arrow = tablerMui(IconArrowUpRight);
const Plus = tablerMui(IconPlus);

// Order follows the four quadrants of the local preview sheet.
const examples = [
    {
        zh: ['日式版画', '浮世绘木版画，富士山雪峰映在平静的湖面上，朱红朝日从山后升起，近景是深蓝色松林与五重塔，暖杏色天空，细腻的和纸纹理。'],
        en: ['Woodblock print', 'A Japanese woodblock print of snow-capped Mount Fuji reflected in a still lake. A vermilion sun rises behind the peak. Ink-blue pines and a pagoda in the foreground, apricot sky, textured washi paper.'],
    },
    {
        zh: ['胶片人像', '仰拍一位短发成年女性的侧脸，微风吹起黑色发丝，闭眼迎向阳光，白衬衣，澄澈的蓝天背景，斑驳光影，细腻的彩色胶片颗粒。'],
        en: ['Film portrait', 'Low-angle film portrait of an adult woman in a white shirt, short black hair catching the breeze, eyes closed in dappled sunlight against a clear blue sky. Fine color film grain.'],
    },
    {
        zh: ['产品摄影', '琥珀色透明香水瓶，黑色瓶盖，置于层叠的粗粝砂岩上。午后阳光穿透瓶身，棕榈叶投下斜影，暖沙色背景，极简商业静物摄影。'],
        en: ['Product photo', 'Minimal studio still life of an amber perfume bottle with a black cap on rough sandstone blocks. Afternoon light shines through the glass, diagonal palm shadows on a warm sand backdrop.'],
    },
    {
        zh: ['3D 童话', '一只毛茸茸的白色圆形小精灵，围着红色针织围巾，举着绿叶伞站在苔藓上，深青色微缩森林里漂浮着金色萤火虫，柔和的体积光，立体定格动画质感。'],
        en: ['3D fantasy', 'A tiny fluffy white round creature in a red knitted scarf holding a leaf umbrella on moss. Golden fireflies float in a miniature teal forest, soft shafts of light, tactile 3D stop-motion style.'],
    },
];

const focusRing = {
    '&.Mui-focusVisible': { outline: '3px solid', outlineColor: 'primary.main', outlineOffset: 2 },
};

function Section({ title, hint, children }: { title: string; hint: string; children: React.ReactNode }) {
    return (
        <Box component="section">
            <Stack direction="row" sx={{ alignItems: 'baseline', justifyContent: 'space-between', gap: 1, mb: 1.5, flexWrap: 'wrap' }}>
                <Typography variant="h3" component="h2">{title}</Typography>
                <Typography variant="body2" color="text.secondary">{hint}</Typography>
            </Stack>
            {children}
        </Box>
    );
}

interface Props {
    // A style card: a new drawing that already holds this prompt.
    onStart: (name: string, prompt: string) => void;
    // The blank card: a new, empty drawing.
    onBlank: () => void;
    // Absent when Tingly-Design is off: the design row is not shown.
    onDesign?: (kind: Kind) => void;
}

// The start page: pick a starting point. Nothing is typed here; the workspace
// the card opens is where the prompt and every setting live.
export function ImageHome({ onStart, onBlank, onDesign }: Props) {
    const { i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    const locale = zh ? 'zh' : 'en';
    return (
        <Stack spacing={imageStart.sectionGap} sx={{ minWidth: 0 }}>
            <Section
                title={zh ? '生图' : 'Generate images'}
                hint={zh ? '点击卡片，带着提示词开一条新会话' : 'Select a card to open a new session with its prompt'}
            >
                <Box sx={{ display: 'grid', gridTemplateColumns: { xs: grid.cols(imageStart.styleColumns.xs), md: grid.cols(imageStart.styleColumns.md) }, gap: imageStart.styleGap }}>
                    <ButtonBase onClick={onBlank} sx={{
                        aspectRatio: imageStart.cardAspect, borderRadius: radius.card, border: '1.5px dashed',
                        borderColor: 'divider', flexDirection: 'column', gap: 0.5, color: 'primary.main',
                        '&:hover': { bgcolor: 'action.hover' }, ...focusRing,
                    }}>
                        <Plus />
                        <Typography component="span" sx={{ ...textRole.sectionTitle }}>{zh ? '自定义' : 'Custom'}</Typography>
                        <Typography component="span" variant="caption" color="text.secondary">{zh ? '空白新会话' : 'Blank session'}</Typography>
                    </ButtonBase>
                    {examples.map((example, index) => {
                        const [title, text] = zh ? example.zh : example.en;
                        return (
                            <ButtonBase key={title} onClick={() => onStart(title, text)} sx={{
                                aspectRatio: imageStart.cardAspect, borderRadius: radius.card, overflow: 'hidden',
                                color: 'common.white', alignItems: 'flex-end', justifyContent: 'space-between',
                                '&:hover img': { transform: 'scale(1.045)' }, ...focusRing,
                            }}>
                                <Box component="img" alt="" src={inspiration} sx={{
                                    position: 'absolute', width: '202%', height: '202%', maxWidth: 'none',
                                    left: index % 2 ? '-101.5%' : '-0.5%', top: index >= 2 ? '-101.5%' : '-0.5%',
                                    transition: transition('transform', 'base'),
                                }} />
                                <Stack direction="row" sx={{
                                    position: 'relative', width: '100%', alignItems: 'center', justifyContent: 'space-between',
                                    p: { xs: 1, sm: 2 }, pt: { xs: 3, sm: 6 },
                                    background: `linear-gradient(transparent, ${overlay.buttonHover})`,
                                }}>
                                    <Typography component="span" sx={{ color: 'common.white', ...textRole.sectionTitle, fontSize: { xs: fontSizes.base, sm: fontSizes.title } }}>{title}</Typography>
                                    <Arrow fontSize="small" sx={{ display: { xs: 'none', sm: 'block' } }} />
                                </Stack>
                            </ButtonBase>
                        );
                    })}
                </Box>
            </Section>
            {onDesign && (
                <Section
                    title={zh ? '设计' : 'Design'}
                    hint={zh ? '点击类型，新建对应的设计项目' : 'Select a kind to start a design project'}
                >
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: grid.cols(imageStart.kindColumns.xs), md: grid.cols(imageStart.kindColumns.md) }, gap: imageStart.kindGap }}>
                        {kinds.map(kind => {
                            const info = getProjectKindInfo(kind, { locale });
                            return (
                                <ButtonBase key={kind} onClick={() => onDesign(kind)} sx={{
                                    borderRadius: radius.card, border: 1, borderColor: 'divider', bgcolor: 'background.paper',
                                    p: 2, gap: 1.5, justifyContent: 'flex-start', alignItems: 'flex-start', textAlign: 'left',
                                    '&:hover': { bgcolor: 'action.hover' }, ...focusRing,
                                }}>
                                    <Box sx={{ color: 'primary.main', display: 'flex', pt: 0.25 }}><ProjectIcon kind={kind} size={24} /></Box>
                                    <Stack sx={{ minWidth: 0, flex: 1 }}>
                                        <Typography component="span" sx={{ ...textRole.sectionTitle }}>{info.label}</Typography>
                                        <Typography component="span" variant="caption" color="text.secondary" sx={{
                                            display: { xs: 'none', sm: '-webkit-box' }, WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden',
                                        }}>{info.description}</Typography>
                                    </Stack>
                                    <Arrow fontSize="small" sx={{ color: 'text.secondary' }} />
                                </ButtonBase>
                            );
                        })}
                    </Box>
                </Section>
            )}
        </Stack>
    );
}

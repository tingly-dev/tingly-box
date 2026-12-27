import { useRef, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { IconArrowUpRight, IconAdjustmentsHorizontal, IconPhotoPlus } from '@tabler/icons-react';
import { ContentPaste, FileUpload, tablerMui } from '@/components/icons';
import { radius } from '@tingly/ui/theme/radius';
import { elevation } from '@tingly/ui/theme/elevation';
import { overlay } from '@tingly/ui/theme/overlay';
import { fontSizes } from '@tingly/ui/theme/fonts';
import inspiration from './inspiration.webp';

const Adjust = tablerMui(IconAdjustmentsHorizontal);
const Reference = tablerMui(IconPhotoPlus);
const Arrow = tablerMui(IconArrowUpRight);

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

interface Props {
    modes: ReactNode;
    tabs: ReactNode;
    prompt: ReactNode;
    references: ReactNode;
    hasReferences: boolean;
    model: ReactNode;
    settings: ReactNode;
    generate: ReactNode;
    onExample: (text: string) => void;
    onImport: (files: FileList | File[]) => void;
    onPasteImage: () => void;
    onDropFiles: (files: FileList, onImages: (images: File[]) => void) => void;
}

export function ImageStart(props: Props) {
    const { i18n, t } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    const [showSettings, setShowSettings] = useState(false);
    const [showReferences, setShowReferences] = useState(false);
    const fileInput = useRef<HTMLInputElement>(null);
    const referencesOpen = showReferences || props.hasReferences;
    return (
        <Stack spacing={4} sx={{ minWidth: 0 }}>
            <Stack spacing={1.5} sx={{
                p: { xs: 1.5, sm: 2.5 }, bgcolor: 'background.paper', border: 1,
                borderColor: 'divider', borderRadius: radius.card, boxShadow: elevation.lifted,
                '&:focus-within': { borderColor: 'primary.main' },
            }}>
                {props.modes}
                {props.tabs}
                {props.prompt}
                <Box hidden={!referencesOpen}>{props.references}</Box>
                {showSettings && props.settings}
                <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1, alignItems: 'center', borderTop: 1, borderColor: 'divider', pt: 2 }}>
                    <Box sx={{ width: { xs: '100%', sm: 212 }, minWidth: 0 }}>{props.model}</Box>
                    <Button color={referencesOpen ? 'primary' : 'inherit'} startIcon={<Reference />}
                        aria-expanded={referencesOpen} disabled={props.hasReferences}
                        onClick={() => setShowReferences(!showReferences)}>
                        {t('playground.referenceImages', { defaultValue: 'Reference images' })}
                    </Button>
                    <Button color={showSettings ? 'primary' : 'inherit'} startIcon={<Adjust />}
                        aria-expanded={showSettings} onClick={() => setShowSettings(!showSettings)}>
                        {zh ? '生成设置' : 'Settings'}
                    </Button>
                    <Box sx={{ ml: 'auto', width: { xs: '100%', sm: 'auto' }, minWidth: 140 }}>{props.generate}</Box>
                </Stack>
            </Stack>
            <Box>
                <Stack direction="row" sx={{ alignItems: 'baseline', justifyContent: 'space-between', gap: 1, mb: 2, flexWrap: 'wrap' }}>
                    <Typography variant="h3" component="h2">{zh ? '创作灵感' : 'Inspiration'}</Typography>
                    <Typography variant="body2" color="text.secondary">
                        {zh ? '点击图片，试用提示词' : 'Select an image to try its prompt'}
                    </Typography>
                </Stack>
                <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'repeat(2, 1fr)', md: 'repeat(4, 1fr)' }, gap: { xs: 1.5, sm: 2 } }}>
                    {examples.map((example, index) => {
                        const [title, text] = zh ? example.zh : example.en;
                        return (
                            <ButtonBase key={title} onClick={() => props.onExample(text)} sx={{
                                aspectRatio: '4 / 5', borderRadius: radius.card, overflow: 'hidden',
                                color: 'common.white', alignItems: 'flex-end', justifyContent: 'space-between',
                                '&:hover img': { transform: 'scale(1.045)' },
                                '&.Mui-focusVisible': { outline: '3px solid', outlineColor: 'primary.main', outlineOffset: 2 },
                            }}>
                                <Box component="img" alt="" src={inspiration} sx={{
                                    position: 'absolute', width: '202%', height: '202%', maxWidth: 'none',
                                    left: index % 2 ? '-101.5%' : '-0.5%', top: index >= 2 ? '-101.5%' : '-0.5%',
                                    transition: 'transform 250ms ease',
                                }} />
                                <Stack direction="row" sx={{
                                    position: 'relative', width: '100%', alignItems: 'center', justifyContent: 'space-between',
                                    p: { xs: 1.5, sm: 2 }, pt: { xs: 4, sm: 6 },
                                    background: `linear-gradient(transparent, ${overlay.buttonHover})`,
                                }}>
                                    <Typography component="span" sx={{ color: 'common.white', fontSize: fontSizes.title, fontWeight: 600 }}>{title}</Typography>
                                    <Arrow fontSize="small" />
                                </Stack>
                            </ButtonBase>
                        );
                    })}
                </Box>
            </Box>
            <Stack direction="row" onDragOver={event => event.preventDefault()} onDrop={event => {
                event.preventDefault();
                props.onDropFiles(event.dataTransfer.files, props.onImport);
            }} sx={{ gap: 1, flexWrap: 'wrap', alignItems: 'center', border: '1px dashed', borderColor: 'divider', borderRadius: radius.card, px: 2, py: 1.5 }}>
                <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto' }}>
                    {zh ? '拖入已有图片，直接裁剪、切分或局部重绘' : 'Drop an image here to crop, slice or mask it'}
                </Typography>
                <input hidden multiple type="file" ref={fileInput} accept="image/png,image/jpeg,image/webp" onChange={event => {
                    if (event.target.files?.length) props.onImport(event.target.files);
                    event.target.value = '';
                }} />
                <Button size="small" startIcon={<FileUpload />} onClick={() => fileInput.current?.click()}>{t('playground.importFile')}</Button>
                <Button size="small" startIcon={<ContentPaste />} onClick={props.onPasteImage}>{t('playground.importClipboard')}</Button>
            </Stack>
        </Stack>
    );
}

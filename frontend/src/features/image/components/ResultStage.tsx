import { SvgEditButton } from './SvgEditButton';
import { useEffect, useRef, useState } from 'react';
import { Box, Button, ButtonBase, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { IconChevronLeft, IconChevronRight, IconPhotoPlus, IconLayoutSidebarRight } from '@tabler/icons-react';
import { Download, Edit, OpenInFull, tablerMui } from '@/components/icons';
import { radius } from '@tingly/ui/theme/radius';
import { elevation } from '@tingly/ui/theme/elevation';
import type { GalleryTile, GenerationRun, SelectedImage } from '../ImageGenPlayground.types';
import { THUMB_EDGE_BADGE } from '../imageThumbnails';
import ThumbImage from '../ThumbImage';
import { useGifPlayback } from './GifPlayback';
import { runImage } from './imageGenSession';

const Previous = tablerMui(IconChevronLeft);
const Next = tablerMui(IconChevronRight);
const Tools = tablerMui(IconLayoutSidebarRight);
const Reference = tablerMui(IconPhotoPlus);

type Output = Extract<GalleryTile, { kind: 'output' }>;

interface Props {
    outputs: Output[];
    onOpen: (image: SelectedImage) => void;
    onDownload: (image: SelectedImage) => void;
    onUseAsReference: (src: string) => void;
    onReuse: (run: GenerationRun) => void;
}

// Selection is local to the preview. Only an explicit reuse changes the editor.
export function ResultStage({ outputs, onOpen, onDownload, onUseAsReference, onReuse }: Props) {
    const { t, i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    const [selection, select] = useState(outputs[0].key);
    const index = Math.max(0, outputs.findIndex(tile => tile.key === selection));
    const { run, src, imageIndex } = outputs[index];
    const image = runImage(run, 'output', imageIndex, src);
    const [dimensions, setDimensions] = useState<{ src: string; size: string }>();
    const gif = useGifPlayback(image.mimeType === 'image/gif' || run.output?.format === 'gif' ? src : undefined,
        run.prompt, (width, height) => setDimensions({ src, size: `${width} × ${height}` }));
    const strip = useRef<HTMLDivElement>(null);
    const multiple = outputs.length > 1;
    const move = (step: number) => select(outputs[(index + step + outputs.length) % outputs.length].key);
    const zoom = zh ? '放大预览' : 'Open preview';
    useEffect(() => {
        const track = strip.current;
        const thumb = track?.children[index] as HTMLElement | undefined;
        if (track && thumb) track.scrollLeft = thumb.offsetLeft - (track.clientWidth - thumb.offsetWidth) / 2;
    }, [index]);

    return (
        <Stack data-testid="imagegen-result-stage" spacing={1.5} sx={{ flex: 1, minHeight: 0 }}
            onKeyDown={event => {
                if (!multiple || !['ArrowLeft', 'ArrowRight'].includes(event.key)) return;
                event.preventDefault();
                move(event.key === 'ArrowLeft' ? -1 : 1);
            }}>
            <Box sx={{
                position: 'relative', flex: 1, minHeight: 0, bgcolor: 'action.hover',
                borderRadius: radius.card, overflow: 'hidden',
                backgroundImage: theme => `radial-gradient(${theme.palette.divider} 0.8px, transparent 1px)`,
                backgroundSize: '16px 16px',
            }}>
                <ButtonBase aria-label={zoom} onClick={() => onOpen(image)} sx={{
                    width: '100%', height: '100%', cursor: 'zoom-in', p: { xs: 1.5, sm: 2.5 },
                    '&.Mui-focusVisible': { outline: '2px solid', outlineOffset: -2, outlineColor: 'primary.main' },
                }}>
                    {gif.surface ?? <Box component="img" key={src} src={src} alt={run.prompt}
                        onLoad={({ currentTarget }) => setDimensions({ src, size: `${currentTarget.naturalWidth} × ${currentTarget.naturalHeight}` })}
                        sx={{ width: '100%', height: '100%', objectFit: 'contain', filter: 'drop-shadow(0 3px 6px var(--image-shadow))',
                            '--image-shadow': theme => theme.palette.divider }} />}
                </ButtonBase>
                {multiple && [-1, 1].map(step => (
                    <IconButton key={step} onClick={() => move(step)}
                        aria-label={step < 0 ? (zh ? '上一张' : 'Previous image') : (zh ? '下一张' : 'Next image')}
                        sx={{
                            position: 'absolute', top: '50%', transform: 'translateY(-50%)',
                            [step < 0 ? 'left' : 'right']: 10, bgcolor: 'background.paper',
                            boxShadow: elevation.raised, '&:hover': { bgcolor: 'background.default', color: 'primary.main' },
                        }}>
                        {step < 0 ? <Previous /> : <Next />}
                    </IconButton>
                ))}
                {(image.mimeType === 'image/svg+xml' || run.output?.format === 'svg') && (
                    <Box sx={{ position: 'absolute', top: 10, left: 10, bgcolor: 'background.paper', borderRadius: radius.row }}>
                        <SvgEditButton key={src} image={image} zh={zh} />
                    </Box>
                )}
                <Tooltip title={zoom}>
                    <IconButton aria-label={zoom} onClick={() => onOpen(image)} size="small" sx={{
                        position: 'absolute', right: 10, top: 10, bgcolor: 'background.paper',
                        '&:hover': { bgcolor: 'background.default', color: 'primary.main' },
                    }}><OpenInFull fontSize="small" /></IconButton>
                </Tooltip>
            </Box>
            {gif.controls}
            {multiple && (
                <Stack direction="row" ref={strip} sx={{ position: 'relative', gap: 1, overflowX: 'auto', flexShrink: 0, scrollbarWidth: 'thin' }}>
                    {outputs.map((tile, i) => (
                        <ButtonBase key={tile.key} aria-pressed={index === i}
                            aria-label={t('playground.resultAlt', { defaultValue: 'Generated image {{number}}', number: i + 1 })}
                            onClick={() => select(tile.key)}
                            sx={{
                                flexShrink: 0, width: 58, height: 58, border: 2, borderRadius: radius.row, p: 0.25,
                                borderColor: i === index ? 'primary.main' : 'transparent',
                                '&:hover, &.Mui-focusVisible': { borderColor: 'primary.light' },
                            }}>
                            <ThumbImage src={tile.src} alt="" edge={THUMB_EDGE_BADGE} sx={{ borderRadius: radius.chip, overflow: 'hidden' }} />
                        </ButtonBase>
                    ))}
                </Stack>
            )}
            <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5, flexWrap: 'wrap', justifyContent: 'flex-end',
                '& button': { minWidth: 0, px: { xs: 0.5, sm: 1 } },
                '& .MuiButton-startIcon': { display: { xs: 'none', sm: 'inherit' } } }}>
                <Typography variant="caption" color="text.secondary" aria-live="polite" noWrap
                    sx={{ flex: { xs: '1 0 100%', lg: '1 1 100px' }, minWidth: 0 }} title={run.prompt}>
                    {[multiple && `${index + 1} / ${outputs.length}`, dimensions?.src === src && dimensions.size, run.model].filter(Boolean).join(' · ')}
                </Typography>
                <Button size="small" color="inherit" startIcon={<Tools />} onClick={() => onOpen({ ...image, openTools: true })}>
                    {zh ? '编辑工具' : 'Editing tools'}
                </Button>
                <Button size="small" color="inherit" startIcon={<Edit />} onClick={() => onReuse(run)}>
                    {zh ? '复用参数' : 'Reuse request'}
                </Button>
                <Button size="small" color="inherit" startIcon={<Reference />} onClick={() => onUseAsReference(src)}>
                    {t('playground.useAsReference', { defaultValue: 'Use as reference' })}
                </Button>
                <Button size="small" variant="outlined" startIcon={<Download />} onClick={() => onDownload(image)}>
                    {t('playground.download', { defaultValue: 'Download' })}
                </Button>
            </Stack>
        </Stack>
    );
}

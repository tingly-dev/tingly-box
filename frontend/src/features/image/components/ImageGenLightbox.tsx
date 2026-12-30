import { SvgEditButton } from './SvgEditButton';
import {
    ButtonBase,
    Dialog,
    Button,
    Divider,
    DialogTitle,
    IconButton,
    Stack,
    Typography,
} from '@mui/material';
import { useRef, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Brush, Check, Close, ContentCopy, Create, Download, Edit, RestartAlt, tablerMui } from '@/components/icons';
import { IconBookmarkPlus, IconPhotoScan, IconChevronLeft, IconChevronRight, IconLayoutSidebarRight, IconCrop } from '@tabler/icons-react';
import { fullBleedDialogPaperSx } from './ImageGenPlayground.chrome';
import type { GenerationRun, SelectedImage } from '../ImageGenPlayground.types';
import type { LightboxFrame } from './useImageGenLightbox';
import type { ReferenceImage } from './ImageGenReferenceImages';
import { keepImage, useAssets } from '../library/assetStore';
import { extensionForMime } from '@tingly/vision';
import { deriveLabel } from '../profiles/promptLabel';
import { PreviewCanvas } from './PreviewCanvas';
import ThumbImage from '../ThumbImage';
import { THUMB_EDGE_BADGE } from '../imageThumbnails';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';
import { breakpoint } from '@tingly/ui/theme/responsive';
import { imageScrollMax } from '../imageTokens';

// Kept shows as a check: Tabler's filled bookmark loses its fill through
// tablerMui and would render as nothing.
const BookmarkPlus = tablerMui(IconBookmarkPlus);
const PhotoScan = tablerMui(IconPhotoScan);

const Prev = tablerMui(IconChevronLeft);
const Next = tablerMui(IconChevronRight);
const Tools = tablerMui(IconLayoutSidebarRight);
const Crop = tablerMui(IconCrop);

interface ImageGenLightboxProps {
    selectedImage: SelectedImage | null;
    onClose: () => void;
    onKeyDown: (event: React.KeyboardEvent) => void;
    // The run the open image belongs to, if any — it enables the "put this
    // request back in the panel" action and the filmstrip.
    lightboxRun?: GenerationRun;
    lightboxFilm: LightboxFrame[];
    onShowFrame: (frame: LightboxFrame) => void;
    promptCopied: boolean;
    onCopyPrompt: (text: string) => void;
    onGetPrompt: (src: string, name: string) => void;
    reuseLabel: string;
    onReuseRun: (run: GenerationRun) => void;
    onMask: (image: SelectedImage) => void;
    onSlice: (image: SelectedImage) => void;
    onDownload: (image: SelectedImage) => void;
    // The request's reference images, so a `reference` image can tell whether
    // it is a re-openable sketch.
    referenceImages: ReferenceImage[];
    onEditSketch: (index: number | null) => void;
    onUseAsReference: (src: string) => void;
}

// The full-bleed image viewer shared by every image on the panel — outputs,
// a run's originals, references, imports. One timeline of actions (copy the
// prompt, reuse the request, slice, download) over whichever picture is open.
const ImageGenLightbox: React.FC<ImageGenLightboxProps> = ({
    selectedImage,
    onClose,
    onKeyDown,
    lightboxRun,
    lightboxFilm,
    onShowFrame,
    promptCopied,
    onCopyPrompt,
    onGetPrompt,
    reuseLabel,
    onReuseRun,
    onMask,
    onSlice,
    onDownload,
    referenceImages,
    onEditSketch,
    onUseAsReference,
}) => {
    const { t, i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    const [toolsOpen, setToolsOpen] = useState(() => selectedImage?.openTools || window.innerWidth >= breakpoint.md);
    const strip = useRef<HTMLDivElement>(null);
    const current = lightboxFilm.findIndex(f => f.kind === selectedImage?.kind && f.index === selectedImage.index);
    useEffect(() => {
        if (current < 0) return;
        const thumb = strip.current?.querySelector('[aria-current="true"]');
        thumb?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }, [current]);
    // "Keep" puts any image on the panel — a result, an import, a reference —
    // into the library. The only way in: nothing is added behind the user's back.
    const assets = useAssets();

    const kept = Boolean(selectedImage && assets.some((asset) => asset.src === selectedImage.src));
    const keepLabel = kept
        ? t('imageLibrary.kept', { defaultValue: 'In the library' })
        : t('imageLibrary.keep', { defaultValue: 'Keep in library' });
    // On by default — a mask was painted to be seen — and remembered while
    // the lightbox stays mounted, so walking the filmstrip does not reset it.
    const [showMask, setShowMask] = useState(true);
    const imageAlt = selectedImage
        ? selectedImage.label ?? (selectedImage.kind === 'output' ? t('playground.resultAlt', { defaultValue: 'Generated image {{number}}', number: selectedImage.index + 1 }) : t('playground.referenceThumbAlt', { defaultValue: 'Reference image {{number}}', number: selectedImage.index + 1 }))
        : '';
    const maskLabel = showMask
        ? t('playground.mask.hideOverlay', { defaultValue: 'Hide mask' })
        : t('playground.mask.showOverlay', { defaultValue: 'Show mask' });
    if (!selectedImage) return null;
    const { src, prompt, kind, index } = selectedImage;
    const name = selectedImage.label ?? `${deriveLabel(prompt, 12) || 'image'}-${index + 1}.${extensionForMime(selectedImage.mimeType ?? '')}`;
    const outputs = lightboxFilm.filter(f => f.kind === 'output');
    const step = (delta: number) => onShowFrame(lightboxFilm[(current + delta + lightboxFilm.length) % lightboxFilm.length]);
    const toolsLabel = zh ? '编辑工具' : 'Editing tools';
    const canMask = kind !== 'reference' || index === 0;
    const keep = () => { void keepImage({ src, name }); };
    const film = (type: LightboxFrame['kind']) => {
        const frames = lightboxFilm.filter(f => f.kind === type);
        if (!frames.length) return null;
        const label = type === 'source' ? t('playground.originalBadge')
            : type === 'reference' ? t('playground.referenceBadge') : t('playground.generatedBadge');
        return (
            <Stack direction="row" data-testid={`imagegen-lightbox-film-${type}`} spacing={1}
                sx={{ flexShrink: 0, alignItems: 'center' }}>
                <Typography variant="caption" sx={{ color: overlay.onDark.textSoft }}>{label}</Typography>
                {frames.map(frame => {
                    const active = frame.kind === kind && frame.index === index;
                    return (
                        <ButtonBase key={frame.index} onClick={() => onShowFrame(frame)} aria-current={active}
                            aria-label={t(type === 'source' ? 'playground.viewSourceImage' : type === 'reference' ? 'playground.referenceThumbAlt' : 'playground.openResult', { number: frame.index + 1 })}
                            sx={{
                                width: { xs: 48, sm: 62 }, height: { xs: 48, sm: 62 }, borderRadius: radius.row,
                                overflow: 'hidden', border: 2, borderColor: active ? 'common.white' : 'transparent',
                                opacity: active ? 1 : 0.7, '&:hover, &:focus-visible': { opacity: 1, borderColor: 'primary.light' },
                            }}>
                            <ThumbImage src={frame.src} alt="" edge={THUMB_EDGE_BADGE} />
                        </ButtonBase>
                    );
                })}
            </Stack>
        );
    };
    return (
        <Dialog open onClose={onClose} onKeyDown={onKeyDown} maxWidth={false} fullWidth
            slotProps={{ paper: { sx: { ...fullBleedDialogPaperSx, overflow: 'hidden' } } }}>
            <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1, px: { xs: 1, sm: 2 }, py: 1.25, borderBottom: 1, borderColor: 'divider' }}>
                <Typography component="span" variant="h4" noWrap sx={{ flex: 1, minWidth: 0 }}>
                    {kind === 'output' ? (zh ? '作品预览' : 'Preview') : imageAlt}
                    {kind === 'output' && outputs.length > 1 && (
                        <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
                            {outputs.findIndex(f => f.index === index) + 1} / {outputs.length}
                        </Typography>
                    )}
                </Typography>
                <IconButton onClick={() => setToolsOpen(!toolsOpen)} aria-label={toolsLabel} title={toolsLabel} aria-pressed={toolsOpen} color={toolsOpen ? 'primary' : 'default'}>
                    <Tools fontSize="small" />
                </IconButton>
                <Button startIcon={<Download />} variant="contained" size="small" onClick={() => onDownload(selectedImage)}>
                    {t('playground.download', { defaultValue: 'Download' })}
                </Button>
                <IconButton onClick={onClose} aria-label={t('playground.closePreview')}><Close /></IconButton>
            </DialogTitle>
            <Stack direction="row" sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
                <Stack sx={{ flex: 1, minWidth: 0, bgcolor: overlay.backdrop, p: { xs: 1, sm: 2 }, gap: 1.5 }}>
                    <Stack direction="row" sx={{ flex: 1, minHeight: 0, alignItems: 'center', gap: 1, position: 'relative' }}>
                        {lightboxFilm.length > 1 && [-1, 1].map(delta => (
                            <IconButton key={delta} onClick={() => step(delta)}
                                aria-label={delta < 0 ? (zh ? '上一张' : 'Previous') : (zh ? '下一张' : 'Next')}
                                sx={{
                                    order: delta, bgcolor: overlay.button, color: 'common.white', border: 1, borderColor: overlay.onDark.line,
                                    position: { xs: 'absolute', sm: 'relative' }, [delta < 0 ? 'left' : 'right']: 0, zIndex: 1,
                                    '&:hover': { bgcolor: overlay.buttonHover },
                                }}>
                                {delta < 0 ? <Prev /> : <Next />}
                            </IconButton>
                        ))}
                        <PreviewCanvas key={src} src={src}
                            animated={selectedImage.mimeType === 'image/gif' || (kind === 'output' && lightboxRun?.output?.format === 'gif')} mask={showMask ? selectedImage.maskSrc : undefined} alt={imageAlt} zh={zh} />
                    </Stack>
                    {lightboxFilm.length > 0 && (
                        <Stack ref={strip} direction="row" sx={{ overflowX: 'auto', flexShrink: 0, scrollbarWidth: 'thin', px: 0.5 }}>
                            <Stack direction="row" spacing={3} sx={{ mx: 'auto' }}>
                                {film('source')}{film('reference')}{film('output')}
                            </Stack>
                        </Stack>
                    )}
                </Stack>
                {toolsOpen && (
                    <Stack component="aside" spacing={2} sx={{
                        width: { xs: '100%', md: 316 }, position: { xs: 'absolute', md: 'static' }, bottom: 0,
                        zIndex: 2, maxHeight: { xs: '65%', md: '100%' }, bgcolor: 'background.paper', overflowY: 'auto', p: 2.5,
                        '& > *': { flexShrink: 0 },
                    }}>
                        <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
                            <Typography variant="h4" component="h3">{toolsLabel}</Typography>
                            <IconButton size="small" aria-label={zh ? '收起工具' : 'Hide tools'} onClick={() => setToolsOpen(false)}><Close fontSize="small" /></IconButton>
                        </Stack>
                        <Stack spacing={1} sx={{ '& button': { justifyContent: 'flex-start', px: 1.5, py: 1, bgcolor: 'action.hover', '&:hover': { bgcolor: 'action.selected' } } }}>
                            {(selectedImage.mimeType === 'image/svg+xml' || (kind === 'output' && lightboxRun?.output?.format === 'svg')) && (
                                <SvgEditButton key={src} image={selectedImage} zh={zh} />
                            )}
                            {canMask && (
                                <Button color="inherit" startIcon={<Brush />} onClick={() => onMask(selectedImage)}>
                                    {zh ? '局部重绘' : 'Inpaint area'}
                                </Button>
                            )}
                            <Button color="inherit" startIcon={<Crop />} onClick={() => onSlice(selectedImage)}>
                                {zh ? '裁剪与切分' : 'Crop and slice'}
                            </Button>
                            {kind === 'reference' && referenceImages[index]?.source === 'sketch' && (
                                <Button color="inherit" startIcon={<Create />} onClick={() => onEditSketch(index)}>{t('playground.sketch.editAction')}</Button>
                            )}
                            {kind !== 'reference' && (
                                <Button color="inherit" startIcon={<Edit />} onClick={() => onUseAsReference(src)}>{t('playground.useAsReference')}</Button>
                            )}
                            <Button color="inherit" startIcon={kept ? <Check /> : <BookmarkPlus />} disabled={kept} onClick={keep}>{keepLabel}</Button>
                            {selectedImage.maskSrc && (
                                <Button startIcon={<Brush />} onClick={() => setShowMask(!showMask)} aria-pressed={showMask}
                                    data-testid="imagegen-lightbox-mask-toggle">{maskLabel}</Button>
                            )}
                        </Stack>
                        <Divider />
                        {prompt && (
                            <Stack spacing={1}>
                                <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
                                    <Typography variant="subtitle2">{t('playground.prompt')}</Typography>
                                    <IconButton size="small" onClick={() => onCopyPrompt(prompt)} aria-label={t('playground.copyPrompt')}>
                                        {promptCopied ? <Check fontSize="small" color="success" /> : <ContentCopy fontSize="small" />}
                                    </IconButton>
                                </Stack>
                                <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', lineHeight: 1.7, maxHeight: imageScrollMax.lightboxPrompt, overflow: 'auto' }}>{prompt}</Typography>
                                <Typography variant="caption" color="text.secondary">{[selectedImage.model, selectedImage.size, selectedImage.quality].join(' · ')}</Typography>
                            </Stack>
                        )}
                        {selectedImage.caption && <Typography variant="body2" color="text.secondary">{selectedImage.caption}</Typography>}
                        {lightboxRun && <Button variant="outlined" startIcon={<RestartAlt />} onClick={() => onReuseRun(lightboxRun)}>{reuseLabel}</Button>}
                        <Button startIcon={<PhotoScan />} onClick={() => onGetPrompt(src, name)}>{t('imagePrompt.getPrompt')}</Button>
                    </Stack>
                )}
            </Stack>
        </Dialog>
    );
};

export default ImageGenLightbox;

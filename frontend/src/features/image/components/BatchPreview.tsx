import { Box, ButtonBase, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';
import type { GenerationRun, SelectedImage } from '../ImageGenPlayground.types';
import { THUMB_EDGE_CARD } from '../imageThumbnails';
import ThumbImage from '../ThumbImage';
import { resultSrc, runImage } from './imageGenSession';

export function BatchPreview({ run, onOpen }: { run: GenerationRun; onOpen: (image: SelectedImage) => void }) {
    const { t, i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    const total = Math.max(run.images.length, run.count ?? 1);
    const returned = run.images.filter(image => resultSrc(image)).length;
    const columns = total <= 4 ? 2 : total <= 9 ? 3 : 4;
    return (
        <Stack spacing={1} sx={{ minHeight: 0, flex: 1 }} data-testid="imagegen-batch-preview">
            <Box sx={{
                display: 'grid', gap: 1.25, flex: 1, minHeight: 0, overflowY: 'auto',
                gridTemplateColumns: { xs: 'repeat(2, minmax(0, 1fr))', sm: `repeat(${columns}, minmax(0, 1fr))` },
                gridAutoRows: { xs: total > 4 ? '45%' : '1fr', sm: '1fr' },
            }}>
                {Array.from({ length: total }, (_, index) => {
                    const src = run.images[index] && resultSrc(run.images[index]);
                    if (!src) return (
                        <Stack key={index} data-testid="imagegen-slot-missing" sx={{ justifyContent: 'center', alignItems: 'center', border: '1px dashed', borderColor: 'divider', borderRadius: radius.card }}>
                            <Typography variant="body2" color="text.secondary">{t('playground.emptyResult')}</Typography>
                        </Stack>
                    );
                    return (
                        <ButtonBase key={index} data-testid="imagegen-batch-image"
                            aria-label={t('playground.openResult', { number: index + 1 })}
                            onClick={() => onOpen(runImage(run, 'output', index, src))}
                            sx={{
                                minHeight: 0, overflow: 'hidden', bgcolor: 'action.hover', borderRadius: radius.card, cursor: 'zoom-in',
                                '&:hover, &.Mui-focusVisible': { outline: '2px solid', outlineOffset: -2, outlineColor: 'primary.main' },
                            }}>
                            <ThumbImage src={src} edge={THUMB_EDGE_CARD} alt="" fit="contain" />
                            <Typography variant="caption" sx={{
                                position: 'absolute', top: 8, left: 8, bgcolor: overlay.plate, color: 'common.white',
                                px: 1, py: 0.25, borderRadius: radius.chip,
                            }}>{index + 1}</Typography>
                        </ButtonBase>
                    );
                })}
            </Box>
            <Typography variant="body2" color="text.secondary">
                {zh ? `本次生成 ${returned} / ${total} 张 · 点击图片放大或编辑` : `${returned} of ${total} images · Select an image to preview or edit`}
            </Typography>
        </Stack>
    );
}

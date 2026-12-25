import { useLayoutEffect, useRef, useState } from 'react';
import { Box, Button, IconButton, Stack, Typography } from '@mui/material';
import { IconMinus, IconPlus, IconArrowsMaximize } from '@tabler/icons-react';
import { tablerMui } from '@/components/icons';
import { useGifPlayback } from './GifPlayback';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';

const Minus = tablerMui(IconMinus);
const Plus = tablerMui(IconPlus);
const Fit = tablerMui(IconArrowsMaximize);

interface Props {
    src: string;
    mask?: string;
    animated?: boolean;
    alt: string;
    zh: boolean;
}

// Measure the viewport and the actual file separately so 100% maps one image
// pixel to one CSS pixel. The overlay always shares the same transform.
export function PreviewCanvas({ src, mask, alt, zh, animated }: Props) {
    const viewport = useRef<HTMLDivElement>(null);
    const [area, setArea] = useState({ width: 0, height: 0 });
    const [size, setSize] = useState({ width: 0, height: 0 });
    const gif = useGifPlayback(animated ? src : undefined, alt, (width, height) => setSize({ width, height }), true);
    const [zoom, setZoom] = useState<number | null>(null);
    const drag = useRef<{ x: number; y: number } | null>(null);
    useLayoutEffect(() => {
        const observer = new ResizeObserver(([entry]) => {
            setArea({ width: entry.contentRect.width, height: entry.contentRect.height });
        });
        observer.observe(viewport.current!);
        return () => observer.disconnect();
    }, []);
    const fit = size.width && size.height ? Math.min(area.width / size.width, area.height / size.height) : 1;
    const scale = zoom ?? fit;
    const width = size.width * scale;
    const height = size.height * scale;
    const pan = width > area.width + 1 || height > area.height + 1;
    useLayoutEffect(() => {
        const el = viewport.current!;
        el.scrollLeft = (width - area.width) / 2;
        el.scrollTop = (height - area.height) / 2;
    }, [width, height, area]);
    const limit = Math.max(4, fit * 2);
    const minimum = Math.min(fit, 0.1);
    const change = (factor: number) => setZoom(Math.min(limit, Math.max(minimum, scale * factor)));
    return (
        <Stack sx={{ height: '100%', minWidth: 0, flex: 1, gap: 1.5 }}>
            <Box ref={viewport} data-testid="imagegen-zoom-area"
                onDoubleClick={() => setZoom(zoom === null ? Math.max(1, fit * 2) : null)}
                onPointerDown={e => {
                    if (!pan || e.pointerType !== 'mouse' || e.button !== 0) return;
                    e.currentTarget.setPointerCapture(e.pointerId);
                    drag.current = { x: e.clientX + e.currentTarget.scrollLeft, y: e.clientY + e.currentTarget.scrollTop };
                }}
                onLostPointerCapture={() => { drag.current = null; }}
                onPointerMove={e => {
                    if (!drag.current) return;
                    e.currentTarget.scrollLeft = drag.current.x - e.clientX;
                    e.currentTarget.scrollTop = drag.current.y - e.clientY;
                }}
                sx={{
                    flex: 1, minHeight: 0, display: 'flex', overflow: 'auto', overscrollBehavior: 'contain',
                    scrollbarWidth: 'none', cursor: pan ? 'grab' : 'zoom-in', '&:active': { cursor: pan ? 'grabbing' : undefined },
                }}>
                <Box sx={{ m: 'auto', position: 'relative', flexShrink: 0, width: width || 1, height: height || 1 }}>
                    {gif.surface ?? <Box component="img" draggable={false} alt={alt} src={src}
                        onLoad={({ currentTarget }) => setSize({ width: currentTarget.naturalWidth, height: currentTarget.naturalHeight })}
                        sx={{ display: 'block', width: '100%', height: '100%', userSelect: 'none' }} />}
                    {mask && <Box component="img" alt="" src={mask} data-testid="imagegen-lightbox-mask"
                        sx={{ position: 'absolute', inset: 0, width: '100%', height: '100%', opacity: 0.55, pointerEvents: 'none' }} />}
                </Box>
            </Box>
            {gif.controls}
            <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'center', gap: 1 }}>
                <Stack direction="row" sx={{
                    alignItems: 'center', bgcolor: overlay.onDark.fill, borderRadius: radius.row, px: 0.5, color: 'common.white',
                    '& button': { color: 'inherit', '&:hover': { bgcolor: overlay.onDark.fillHover } },
                }}>
                    <IconButton size="small" aria-label={zh ? '缩小' : 'Zoom out'} onClick={() => change(0.8)} disabled={scale <= minimum}><Minus fontSize="small" /></IconButton>
                    <Button size="small" title={zh ? '原始大小' : 'Actual size'} onClick={() => setZoom(1)}>{Math.round(scale * 100)}%</Button>
                    <IconButton size="small" aria-label={zh ? '放大' : 'Zoom in'} onClick={() => change(1.25)} disabled={scale >= limit}><Plus fontSize="small" /></IconButton>
                    <Button size="small" startIcon={<Fit />} onClick={() => setZoom(null)}>{zh ? '适应窗口' : 'Fit'}</Button>
                </Stack>
                <Typography variant="caption" sx={{ color: overlay.onDark.textSoft }}>{size.width} × {size.height}</Typography>
            </Stack>
        </Stack>
    );
}

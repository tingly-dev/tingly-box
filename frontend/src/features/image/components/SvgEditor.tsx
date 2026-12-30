import { useEffect, useRef, useState } from 'react';
import { alpha, Box, Button, Dialog, DialogActions, DialogTitle, IconButton, Stack, ToggleButton, ToggleButtonGroup, Typography, useMediaQuery } from '@mui/material';
import { Highlight, themes } from 'prism-react-renderer';
import { IconCode, IconEye, IconLayoutColumns } from '@tabler/icons-react';
import { Close, ContentCopy, Download, RestartAlt } from '@/components/icons';
import { downloadText, slugify } from '@/utils/download';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { fontMono } from '@tingly/ui/theme/fonts';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { overlay } from '@tingly/ui/theme/overlay';
import type { SelectedImage } from '../ImageGenPlayground.types';
import { fullBleedDialogPaperSx } from './ImageGenPlayground.chrome';
import { PreviewCanvas } from './PreviewCanvas';
import { svgError } from './svgSource';
import { media } from '@tingly/ui/theme/responsive';

interface Props {
    image: SelectedImage;
    zh: boolean;
    onClose: () => void;
}

function SourceField({ text, change, zh, errorLine }: { errorLine?: number; text: string; change: (value: string) => void; zh: boolean }) {
    const layer = useRef<HTMLDivElement>(null);
    const highlight = text.length < 100000;
    const style = { fontFamily: fontMono, fontSize: 14, lineHeight: '23px', letterSpacing: 0, tabSize: 2,
        whiteSpace: 'pre', fontVariantLigatures: 'none', m: 0, p: '16px 16px 16px 58px', boxSizing: 'border-box' } as const;
    return <Box sx={{ flex: 1, minHeight: 0, position: 'relative', overflow: 'hidden', bgcolor: themes.oneDark.plain.backgroundColor }}>
        {highlight && <Box aria-hidden ref={layer} sx={{ ...style, width: 'max-content', color: themes.oneDark.plain.color, pointerEvents: 'none' }}>
            <Highlight theme={themes.oneDark} code={text} language="markup">
                {({ tokens, getTokenProps }) => tokens.map((line, i) => (
                    <Box key={i} sx={{ position: 'relative', height: 23,
                        bgcolor: theme => errorLine === i + 1 ? alpha(theme.palette.error.main, 0.26) : undefined }}>
                        <Box component="span" sx={{ position: 'absolute', left: -50, width: 32, textAlign: 'right', opacity: 0.52 }}>{i + 1}</Box>
                        {line.map((token, j) => <span key={j} {...getTokenProps({ token })} />)}
                    </Box>
                ))}
            </Highlight>
        </Box>}
        <Box component="textarea" aria-label={zh ? 'SVG 源码' : 'SVG source'} spellCheck={false} wrap="off"
            value={text} onChange={e => change(e.currentTarget.value)}
            onScroll={e => {
                if (layer.current) layer.current.style.transform = `translate(${-e.currentTarget.scrollLeft}px,${-e.currentTarget.scrollTop}px)`;
            }}
            sx={{ ...style, position: 'absolute', inset: 0, width: '100%', height: '100%', border: 0, resize: 'none',
                bgcolor: 'transparent', color: highlight ? 'transparent' : 'common.white', caretColor: 'common.white',
                '&:focus': { outline: 'none' }, '&::selection': { bgcolor: overlay.onDark.fillHover } }} />
    </Box>;
}

export default function SvgEditor({ image, zh, onClose }: Props) {
    const narrow = useMediaQuery(media.down('md'));
    const [layout, setLayout] = useState('split');
    const mode = narrow && layout === 'split' ? 'source' : layout;
    const [original, setOriginal] = useState<string>();
    const [source, setSource] = useState('');
    const [preview, setPreview] = useState<{ source: string; url: string }>();
    const [error, setError] = useState<ReturnType<typeof svgError>>(null);
    const [compare, setCompare] = useState(false);
    const [confirm, setConfirm] = useState<'reset' | 'close'>();
    const { copied, failed, copy, reset: resetCopy } = useCopyFeedback();
    const dirty = original !== undefined && source !== original;
    const ready = source === preview?.source && !error;
    const close = () => dirty ? setConfirm('close') : onClose();

    useEffect(() => {
        const controller = new AbortController();
        void fetch(image.src, { signal: controller.signal }).then(async response => {
            if (!response.ok) throw new Error();
            const text = await response.text();
            if (controller.signal.aborted) return;
            setOriginal(text);
            setSource(text);
        }).catch(() => {
            if (!controller.signal.aborted) setError({ message: zh ? '无法读取 SVG 源码' : 'Cannot load SVG source' });
        });
        return () => controller.abort();
    }, [image.src, zh]);

    useEffect(() => {
        if (original === undefined) return;
        let cancelled = false;
        const timer = window.setTimeout(async () => {
            const message = svgError(source, zh);
            if (message) { setError(message); return; }
            const url = URL.createObjectURL(new Blob([source], { type: 'image/svg+xml' }));
            const test = new Image();
            test.src = url;
            try {
                await test.decode();
                if (!cancelled) {
                    setPreview({ source, url });
                    setError(null);
                    return;
                }
            } catch {
                if (!cancelled) setError({ message: zh ? '无法渲染 SVG' : 'Cannot render SVG' });
            }
            URL.revokeObjectURL(url);
        }, 200);
        return () => { cancelled = true; window.clearTimeout(timer); };
    }, [source, original, zh]);
    useEffect(() => () => {
        if (preview) URL.revokeObjectURL(preview.url);
    }, [preview]);

    const change = (value: string) => {
        setSource(value);
        setCompare(false);
        resetCopy();
    };
    const copyLabel = copied ? (zh ? '已复制' : 'Copied')
        : failed ? (zh ? '复制失败' : 'Copy failed')
        : (zh ? '复制源码' : 'Copy source');
    const reset = zh ? '还原原稿' : 'Reset';
    const exportSvg = () => downloadText(source, slugify(image.prompt || image.label || 'image') + '-edited.svg', 'image/svg+xml');
    const status = error ? error.message + (preview ? (zh ? ' · 保留上次有效预览' : ' · Showing last valid preview') : '')
        : !ready ? (zh ? '正在更新…' : 'Updating…') : (zh ? '预览已同步' : 'Preview updated');
    return <Dialog open onClose={close} fullWidth maxWidth={false} aria-label={zh ? 'SVG 编辑器' : 'SVG editor'}
        onKeyDown={event => {
            if (event.key !== 'Escape') event.stopPropagation();
            if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
                event.preventDefault();
                if (ready) exportSvg();
            }
        }}
        slotProps={{ paper: { sx: { ...fullBleedDialogPaperSx, overflow: 'hidden' } } }}>
        <Stack direction="row" sx={{ p: 1.5, alignItems: 'center', borderBottom: 1, borderColor: 'divider', gap: 1, flexWrap: 'wrap' }}>
            <Typography variant="h4" sx={{ flex: 1 }}>{zh ? 'SVG 编辑器' : 'SVG editor'}</Typography>
            <ToggleButtonGroup size="small" exclusive value={mode} onChange={(_, next) => next && setLayout(next)}
                sx={{ order: narrow ? 1 : 0, width: narrow ? '100%' : 'auto', '& button': { flex: 1, gap: 0.75, px: 2, whiteSpace: 'nowrap' } }}>
                <ToggleButton value="preview"><IconEye size={iconSize.md} />{zh ? '预览' : 'Preview'}</ToggleButton>
                {!narrow && <ToggleButton value="split"><IconLayoutColumns size={iconSize.md} />{zh ? '分屏' : 'Split'}</ToggleButton>}
                <ToggleButton value="source"><IconCode size={iconSize.md} />{zh ? '源码' : 'Source'}</ToggleButton>
            </ToggleButtonGroup>
            <Stack direction="row" sx={{ flex: narrow ? 'none' : 1, justifyContent: 'end', gap: 1 }}>
                <Button variant="contained" startIcon={<Download />} disabled={!ready} onClick={exportSvg}>{zh ? '导出 SVG' : 'Export SVG'}</Button>
                <IconButton aria-label={zh ? '关闭编辑器' : 'Close editor'} onClick={close}><Close /></IconButton>
            </Stack>
        </Stack>
        <Stack direction="row" sx={{ flex: 1, minHeight: 0 }}>
            <Stack sx={{ display: mode === 'source' ? 'none' : 'flex', flex: 1, minWidth: 0 }}>
                <Stack direction="row" sx={{ alignItems: 'center', px: 2, height: 48 }}>
                    <Typography variant="subtitle2" sx={{ flex: 1 }}>{compare ? (zh ? '生成原稿' : 'Original') : (zh ? '实时预览' : 'Live preview')}</Typography>
                    <Button size="small" disabled={!dirty} aria-pressed={compare} onClick={() => setCompare(!compare)}>
                        {compare ? (zh ? '返回修改稿' : 'Show edits') : (zh ? '对比原稿' : 'Show original')}
                    </Button>
                </Stack>
                <Box sx={{ flex: 1, minHeight: 0, bgcolor: overlay.backdrop, p: 2 }}>
                    <PreviewCanvas src={compare ? image.src : preview?.url ?? image.src} alt={image.prompt} zh={zh}/>
                </Box>
            </Stack>
            <Stack sx={{ display: mode === 'preview' ? 'none' : 'flex', flex: 1, minWidth: 0 }}>
                <Stack direction="row" sx={{ alignItems: 'center', gap: 1, px: 1.5, height: 48 }}>
                    <Typography variant="subtitle2" noWrap sx={{ flex: 1 }}>source.svg{dirty && ' *'}</Typography>
                    <Button size="small" startIcon={<RestartAlt />} disabled={!dirty} onClick={() => setConfirm('reset')}>{reset}</Button>
                    <Button size="small" startIcon={<ContentCopy />} disabled={!source} onClick={() => copy(source)}>{copyLabel}</Button>
                </Stack>
                {original !== undefined && <SourceField errorLine={error?.line} text={source} change={change} zh={zh}/>}
            </Stack>
        </Stack>
        <Stack direction="row" sx={{ px: 2, py: 1, gap: 1, alignItems: 'center' }}>
            <Typography variant="caption" role="status" color={error ? 'error.main' : ready ? 'success.main' : 'text.secondary'} sx={{ flex: 1 }}>● {status}</Typography>
            {!narrow && <Typography variant="caption" color="text.secondary">{zh ? '导出为新文件，保留生成原稿' : 'Exports a new file. Original preserved.'}</Typography>}
        </Stack>
        <Dialog open={Boolean(confirm)} onClose={() => setConfirm(undefined)}>
            <DialogTitle>{confirm === 'reset' ? (zh ? '放弃修改并还原原稿？' : 'Discard edits and reset?') : (zh ? '关闭后将丢失当前修改，确认关闭？' : 'Close and discard edits?')}</DialogTitle>
            <DialogActions>
                <Button onClick={() => setConfirm(undefined)}>{zh ? '继续编辑' : 'Keep editing'}</Button>
                <Button color="error" onClick={() => {
                    if (confirm === 'close') onClose();
                    else change(original ?? '');
                    setConfirm(undefined);
                }}>{confirm === 'reset' ? reset : (zh ? '放弃修改' : 'Discard changes')}</Button>
            </DialogActions>
        </Dialog>
    </Dialog>;
}

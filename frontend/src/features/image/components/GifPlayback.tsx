import { useEffect, useRef, useState, type RefObject } from 'react';
import { Box, IconButton, Slider, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { IconPlayerSkipBack, IconPlayerSkipForward } from '@tabler/icons-react';
import { Pause, PlayArrow, tablerMui } from '@/components/icons';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';
import { openGif, type GifFrames } from './gifFrames';

const Previous = tablerMui(IconPlayerSkipBack);
const Next = tablerMui(IconPlayerSkipForward);

interface Props {
    src: string;
    canvas: RefObject<HTMLCanvasElement | null>;
    dark: boolean;
    onReady: (src: string, width: number, height: number) => void;
    onError: (src: string) => void;
}

// Give the enlarged player the current frame and return it to the result
// on close. Only the topmost player for a file runs a playback timer.
interface Player {
    suspend: () => { frame: number; playing: boolean };
    resume: (state: { frame: number; playing: boolean }) => void;
}
const players = new Map<string, Player[]>();

// Keep the timer and frame counter local. The surrounding editor and thumbnail
// strip should not rerender on every animation tick.
function GifControls({ src, canvas, dark, onReady, onError }: Props) {
    const zh = useTranslation().i18n.language.startsWith('zh');
    const [count, setCount] = useState(0);
    const [index, setIndex] = useState(0);
    const [playing, setPlaying] = useState(true);
    const [failed, setFailed] = useState(false);
    const controller = useRef<{ seek: (n: number) => void; toggle: () => void } | null>(null);
    const ready = useRef(onReady);
    useEffect(() => { ready.current = onReady; }, [onReady]);

    useEffect(() => {
        const target = canvas.current;
        if (!target) return;
        const abort = new AbortController();
        let reader: GifFrames | undefined;
        let timer: number | undefined;
        let running = true;
        let drawing = false;
        let wanted = 0;
        let shown = -1;
        const fail = () => {
            if (abort.signal.aborted) return;
            reader?.close();
            controller.current = null;
            setFailed(true);
            onError(src);
        };
        // Serialize decoding and coalesce scrubbing into the last requested frame.
        const draw = async () => {
            if (!reader || drawing || abort.signal.aborted) return;
            drawing = true;
            try {
                const frame = wanted;
                const delay = await reader.draw(frame, target);
                if (abort.signal.aborted) return;
                if (shown < 0) ready.current(src, target.width, target.height);
                shown = frame;
                setIndex(frame);
                drawing = false;
                if (wanted !== frame) {
                    void draw();
                } else if (running && reader.count > 1) {
                    const next = (frame + 1) % reader.count;
                    timer = window.setTimeout(() => {
                        wanted = next;
                        void draw();
                    }, delay < 20 ? 100 : delay);
                }
            } catch { fail(); }
        };
        const stack = players.get(src) ?? [];
        const player: Player = {
            suspend() {
                window.clearTimeout(timer);
                const state = { frame: wanted, playing: running };
                running = false;
                return state;
            },
            resume(state) {
                wanted = state.frame;
                running = state.playing;
                setPlaying(running);
                void draw();
            },
        };
        const previous = stack.at(-1)?.suspend();
        if (previous) player.resume(previous);
        stack.push(player);
        players.set(src, stack);
        const load = async () => {
            const response = await fetch(src, { signal: abort.signal });
            if (!response.ok) throw new Error('GIF unavailable');
            reader = await openGif(await response.arrayBuffer());
            if (abort.signal.aborted) { reader.close(); return; }
            setCount(reader.count);
            controller.current = {
                seek(n) {
                    window.clearTimeout(timer);
                    running = false;
                    setPlaying(false);
                    wanted = (n + reader!.count) % reader!.count;
                    if (wanted !== shown) void draw();
                },
                toggle() {
                    window.clearTimeout(timer);
                    running = !running;
                    setPlaying(running);
                    if (running && !drawing) {
                        wanted = (shown + 1) % reader!.count;
                        void draw();
                    }
                },
            };
            void draw();
        };
        void load().catch(fail);
        return () => {
            const active = stack.at(-1) === player;
            stack.splice(stack.indexOf(player), 1);
            if (!stack.length) players.delete(src);
            else if (active) stack.at(-1)?.resume(player.suspend());
            abort.abort();
            window.clearTimeout(timer);
            reader?.close();
            controller.current = null;
        };
    }, [canvas, src, onError]);

    const toggle = playing ? (zh ? '暂停' : 'Pause') : (zh ? '播放' : 'Play');
    const prev = zh ? '上一帧' : 'Previous frame';
    const next = zh ? '下一帧' : 'Next frame';
    const color = dark ? 'common.white' : 'text.primary';
    if (failed) return <Typography variant="caption" sx={{ color }}>{zh ? '当前浏览器无法逐帧预览，已切换到原图' : 'Frame controls unavailable. Showing original GIF.'}</Typography>;
    if (count < 2) return null;
    return (
        <Stack direction="row" data-testid="gif-controls"
            onKeyDown={event => {
                if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
                event.stopPropagation();
                if (event.target instanceof HTMLInputElement) return;
                event.preventDefault();
                controller.current?.seek(index + (event.key === 'ArrowLeft' ? -1 : 1));
            }}
            sx={{
                mx: 'auto', width: '100%', maxWidth: 680, flexShrink: 0, alignItems: 'center',
                color, bgcolor: dark ? overlay.onDark.fill : 'action.hover', borderRadius: radius.row,
                px: { xs: 0.5, sm: 1.5 }, py: 0.5, gap: { xs: 0, sm: 0.5 },
            }}>
            <IconButton size="small" color="inherit" title={prev} aria-label={prev} onClick={() => controller.current?.seek(index - 1)}><Previous fontSize="small" /></IconButton>
            <IconButton size="small" title={toggle} aria-label={toggle} onClick={() => controller.current?.toggle()}
                sx={{ bgcolor: 'primary.main', color: 'common.white', '&:hover': { bgcolor: 'primary.dark' } }}>
                {playing ? <Pause fontSize="small" /> : <PlayArrow fontSize="small" />}
            </IconButton>
            <IconButton size="small" color="inherit" title={next} aria-label={next} onClick={() => controller.current?.seek(index + 1)}><Next fontSize="small" /></IconButton>
            <Slider size="small" min={1} max={count} step={1} value={index + 1}
                aria-label={zh ? '当前帧' : 'Current frame'} valueLabelDisplay="auto"
                onChange={(_, value) => controller.current?.seek(Number(value) - 1)}
                sx={{ mx: 1.75, flex: 1, color: dark ? 'primary.light' : 'primary.main' }} />
            <Typography variant="body2" component="span" sx={{ color: 'inherit', fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}>
                {index + 1} / {count}{zh ? ' 帧' : ''}
            </Typography>
        </Stack>
    );
}

// Present only the preview on a canvas. Download, reuse and library actions
// retain the exact original file, including its timing and all frames.
export function useGifPlayback(src: string | undefined, alt: string, onSize: (width: number, height: number) => void, dark = false) {
    const canvas = useRef<HTMLCanvasElement>(null);
    const [failedSrc, setFailedSrc] = useState<string>();
    const [readySrc, setReadySrc] = useState<string>();
    const failed = failedSrc === src;
    return {
        surface: src && !failed ? (
            <Box key={src} component="canvas" role="img" aria-label={alt} ref={canvas}
                sx={{ width: '100%', height: '100%', display: 'block', objectFit: 'contain', visibility: readySrc === src ? 'visible' : 'hidden' }} />
        ) : null,
        controls: src && (
            <GifControls key={src} src={src} dark={dark} canvas={canvas} onError={setFailedSrc}
                onReady={(url, width, height) => {
                    setReadySrc(url);
                    onSize(width, height);
                }} />
        ),
    };
}

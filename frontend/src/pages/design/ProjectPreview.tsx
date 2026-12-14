import { Box, Stack, Typography } from '@mui/material';
import { useEffect, useRef, useState } from 'react';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import type { Project } from '@/features/design/projects';

type Files = Awaited<ReturnType<DesignClient['files']>>['files'];
type Cover = { html: string; width: number; height: number } | { text: string } | { colors: string[] };

// Only static markup reaches the opaque-origin thumbnail. In particular, a
// project's scripts, navigation and external resources never run in the host.
function staticCover(source: string, width = 1920, height = 1080): Cover | undefined {
    if (!source || source.length > 512 * 1024) return;
    const template = document.createElement('template');
    template.innerHTML = source;
    template.content.querySelectorAll('script,iframe,frame,object,embed,link,meta,base,form,template,title').forEach(n => n.remove());
    const html = `<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'">
        <style>*{box-sizing:border-box;animation:none!important}body,h1,h2,p{margin:0}body{font:32px system-ui;overflow:hidden;background:white}section{width:100vw;height:100vh}x-dc{display:block}</style>${template.innerHTML}`;
    return { html, width: Math.max(1, Number(width) || 1920), height: Math.max(1, Number(height) || 1080) };
}

function coverFromFiles(kind: Project['kind'], files: Files): Cover | undefined {
    const read = (path: string) => files[path]?.content ?? '';
    if (kind === 'design-system') {
        const tokens = JSON.parse(read('tokens.json')).color?.tokens ?? [];
        const colors = tokens.map((token: { value: string }) => token.value)
            .filter((value: unknown) => typeof value === 'string' && CSS.supports('color', value)).slice(0, 7);
        return colors.length ? { colors } : undefined;
    }
    if (kind === 'dashboard') {
        const page = read('files/index.html');
        return page ? staticCover(`<style>body{padding:48px;--cds-font-size-title:48px;--cds-gap-xs:20px}</style>${page}`, 1200, 675) : undefined;
    }
    if (kind === 'docs') {
        const tab = JSON.parse(read('doc.json')).tabs?.[0]?.id;
        const text = read(`tabs/${tab}.md`).slice(0, 480).replace(/^#+\s*/gm, '').trim();
        return text ? { text } : undefined;
    }
    if (kind === 'design') {
        const index = JSON.parse(read('canvas.json'));
        const file = index.order?.find((path: string) => read(path)) ?? Object.keys(files).find(f => f.endsWith('.dc.html'));
        const board = index.boards?.[file];
        return staticCover(read(file), board?.w, board?.h);
    }
    const slides = kind === 'slides';
    const index = JSON.parse(read(slides ? 'deck.json' : 'motion.json'));
    const id = typeof index.cover === 'string' ? index.cover : index.order?.[0];
    const size = slides ? index.size : index.formats?.[Object.keys(index.formats ?? {})[0]]?.size;
    return staticCover(read(`${slides ? 'slides' : 'scenes'}/${id}.html`), size?.[0], size?.[1]);
}

export function ProjectPreview({ project, api }: { project: Project; api: Pick<DesignClient, 'files'> }) {
    const host = useRef<HTMLDivElement>(null);
    const [cover, setCover] = useState<Cover>();
    const [width, setWidth] = useState(0);
    const preview = project.preview;
    useEffect(() => {
        const element = host.current!;
        const resize = () => setWidth(element.clientWidth);
        resize();
        const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(resize) : null;
        observer?.observe(element);
        let active = true;
        const load = async () => {
            try {
                let result: Cover | undefined;
                if (preview?.kind === 'design' && preview.board) result = staticCover(preview.board.source, preview.board.w, preview.board.h);
                if (preview?.kind === 'slides' && preview.cover) result = staticCover(preview.cover.source, preview.cover.size?.[0], preview.cover.size?.[1]);
                if (preview?.kind === 'docs' && preview.excerpt) result = { text: preview.excerpt };
                if (!result) result = coverFromFiles(project.kind, (await api.files(project.name)).files);
                if (active) setCover(result);
            } catch { /* Missing or malformed content must not block opening the project. */ }
        };
        const visible = typeof IntersectionObserver !== 'undefined' ? new IntersectionObserver(entries => {
            if (!entries.some(entry => entry.isIntersecting)) return;
            visible?.disconnect();
            void load();
        }) : null;
        if (visible) visible.observe(element); else void load();
        return () => { active = false; visible?.disconnect(); observer?.disconnect(); };
    }, [api, project.kind, project.name, project.updatedAt, preview]);

    const scale = cover && 'html' in cover ? Math.min(width / cover.width, width * 9 / 16 / cover.height) : 1;
    const glance = preview?.kind === 'design-system' ? preview.glance : undefined;
    const colors = cover && 'colors' in cover ? cover.colors : [glance?.accent, glance?.ink, glance?.surface, glance?.paper].filter(Boolean);
    return <Box ref={host} aria-hidden sx={{ position: 'relative', aspectRatio: '16 / 9', bgcolor: 'action.hover', overflow: 'hidden', display: 'grid', placeItems: 'center', color: 'text.secondary', pointerEvents: 'none' }}>
        {glance && colors.length ? <Stack spacing={1.5} sx={{ width: '100%', height: '100%', p: 3, justifyContent: 'center', backgroundColor: glance.paper, color: glance.ink }}>
            <Typography variant="h4">Aa</Typography>
            <Stack direction="row" spacing={1}>{colors.map((color, i) =>
                <Box key={i} sx={{ width: 32, height: 32, minWidth: 0, backgroundColor: color, border: 1, borderColor: 'divider' }} />)}</Stack>
        </Stack> : cover && 'html' in cover ? <iframe sandbox="" tabIndex={-1} title={project.title} srcDoc={cover.html}
            style={{ position: 'absolute', width: cover.width, height: cover.height, border: 0, transform: `scale(${scale})`, transformOrigin: 'center' }} />
            : cover && 'text' in cover ? <Typography variant="body2" sx={{ p: 3, '&::first-line': { fontWeight: 600 }, alignSelf: 'start', width: '100%', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', color: 'text.primary' }}>{cover.text}</Typography>
                : <ProjectIcon kind={project.kind} size={40} />}
    </Box>;
}

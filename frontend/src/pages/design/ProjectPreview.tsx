import { Box } from '@mui/material';
import { useEffect, useRef, useState } from 'react';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import type { ProjectPreviewData } from '@tingly-dev/tingly-design/react/preview';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import type { Project } from '@/features/design/projects';

type PreviewModule = typeof import('@tingly-dev/tingly-design/react/preview');

// Go v0.2.0 (as v0.1.0) returns partial cards. Keep the list preview while the SDK
// derives missing cover data from files; never load files for offscreen cards.
function needsFiles(preview?: ProjectPreviewData) {
    switch (preview?.kind) {
        case 'design': return !preview.board?.source;
        case 'slides': return !preview.cover?.source;
        case 'motion': return !preview.still?.source;
        case 'docs': return !preview.excerpt;
        case 'design-system': return !preview.colors?.length && !preview.glance?.accent;
        case 'dashboard': return false;
        default: return true;
    }
}

export function ProjectPreview({ project, api }: { project: Project; api: Pick<DesignClient, 'files'> }) {
    const host = useRef<HTMLDivElement>(null);
    const [sdk, setSdk] = useState<PreviewModule>();
    const [cover, setCover] = useState<ProjectPreviewData>();
    const { name, kind, preview } = project;
    useEffect(() => {
        let active = true;
        const load = async () => {
            try {
                const module = await import('@tingly-dev/tingly-design/react/preview');
                if (!active) return;
                setSdk(module);
                setCover(undefined);
                if (!needsFiles(preview)) return;
                const { files } = await api.files(name);
                if (!active) return;
                const data = await module.projectPreviewFromFiles(kind, files);
                if (active) setCover(data);
            } catch { /* The project remains accessible via its card. */ }
        };
        const observer = typeof IntersectionObserver !== 'undefined' ? new IntersectionObserver(entries => {
            if (!entries.some(entry => entry.isIntersecting)) return;
            observer?.disconnect();
            void load();
        }) : null;
        if (observer) observer.observe(host.current!); else void load();
        return () => { active = false; observer?.disconnect(); };
    }, [api, kind, name, preview]);
    const fallback = <ProjectIcon kind={kind} size={40} />;
    return <Box ref={host} aria-hidden sx={{ aspectRatio: '16 / 9', bgcolor: 'action.hover', overflow: 'hidden', display: 'grid', placeItems: 'center', color: 'text.secondary', pointerEvents: 'none' }}>
        {sdk ? <sdk.ProjectPreview kind={kind} preview={cover ?? preview} fallback={fallback} /> : fallback}
    </Box>;
}

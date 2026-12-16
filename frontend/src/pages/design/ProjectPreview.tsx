import { Box } from '@mui/material';
import { useEffect, useState } from 'react';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import type { ProjectPreviewData } from '@tingly-dev/tingly-design/react/preview';
import { isPreviewComplete } from '@tingly-dev/tingly-design/react/portal';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import type { Project } from '@/features/design/projects';

type PreviewModule = typeof import('@tingly-dev/tingly-design/react/preview');

// The list calls this only once a row is in view. Go v0.2.0 still sends partial cards; the SDK
// says which, and reads the files only for those.
export function ProjectPreview({ project, api }: { project: Project; api: Pick<DesignClient, 'files'> }) {
    const [sdk, setSdk] = useState<PreviewModule>();
    const [loaded, setLoaded] = useState<{ project: Project; preview?: ProjectPreviewData }>();
    useEffect(() => {
        let active = true;
        void (async () => {
            try {
                const module = await import('@tingly-dev/tingly-design/react/preview');
                if (!active) return;
                setSdk(module);
                if (isPreviewComplete(project)) return;
                const data = await module.loadProjectPreview(api, project);
                if (active) setLoaded({ project, preview: data });
            } catch { /* The project remains accessible via its row. */ }
        })();
        return () => { active = false; };
    }, [api, project]);
    const fallback = <ProjectIcon kind={project.kind} size={40} />;
    return <Box aria-hidden sx={{ aspectRatio: '16 / 9', width: '100%', bgcolor: 'action.hover', overflow: 'hidden', display: 'grid', placeItems: 'center', color: 'text.secondary', pointerEvents: 'none' }}>
        {sdk ? <sdk.ProjectPreview kind={project.kind} preview={(loaded?.project === project ? loaded.preview : undefined) ?? project.preview} fallback={fallback} /> : fallback}
    </Box>;
}

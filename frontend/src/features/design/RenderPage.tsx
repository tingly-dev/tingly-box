import { useMemo } from 'react';
import { Box } from '@mui/material';
import { DesignProvider, DesignEditor } from '@tingly-dev/tingly-design/react';
import { createDesignClient } from '@tingly-dev/tingly-design/client';
import '@tingly-dev/tingly-design/styles.css';

// The page the server's own headless Chrome opens to draw a linked page
// (internal/server/module/design/pages.go): one project, ?p=<name>&lang=<lang>,
// with the Import / Export menu offered as window.tinglyDesign. It sits outside
// the console's login and navigation: the renderer gives that browser a Design
// session cookie, which reaches only the Design API, and nothing else here
// needs one. Nobody is linked to it.
export default function DesignRenderPage() {
    const q = new URLSearchParams(window.location.search);
    const project = q.get('p');
    const client = useMemo(() => createDesignClient({ baseUrl: `${window.location.origin}/api/v1/design/` }), []);
    if (!project) return null;
    return <Box sx={{ position: 'fixed', inset: 0, display: 'flex' }}>
        <DesignProvider client={client} language={q.get('lang') ?? undefined} assetBase="/assets/design/" features={{ headless: true, agent: false, git: false }}>
            <DesignEditor project={project} />
        </DesignProvider>
    </Box>;
}

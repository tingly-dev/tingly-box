import { Box } from '@mui/material';
// @ts-ignore Optional until the public SDK release.
import { DesignProvider, DesignEditor } from '@tingly-dev/tingly-design/react';
// @ts-ignore Optional until the public SDK release.
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import '@tingly-dev/tingly-design/styles.css';

interface Props {
    client: DesignClient;
    project: string;
    open: (name: string | null) => void;
}

export default function Editor({ client, project, open }: Props) {
    return <Box sx={{ position: 'relative', height: '100%', flex: 1, minHeight: 0, overflow: 'hidden' }}>
        <DesignProvider client={client} assetBase="/assets/design/" onNavigate={open} features={{ agent: false, git: false }}>
            <DesignEditor project={project} />
        </DesignProvider>
    </Box>;
}

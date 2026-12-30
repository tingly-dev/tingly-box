import { Box, useTheme } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { DesignProvider, DesignEditor } from '@tingly-dev/tingly-design/react';
import type { DesignClient } from '@tingly-dev/tingly-design/client';
import '@tingly-dev/tingly-design/styles.css';

interface Props {
    client: DesignClient;
    project: string;
    open: (name: string | null) => void;
}

export default function Editor({ client, project, open }: Props) {
    // The editor follows the console's language, not the browser's.
    const { i18n } = useTranslation();
    // The editor and its popovers take TB's light/dark mode; TB's page is left alone.
    const mode = useTheme().palette.mode;
    return <Box sx={{ position: 'relative', height: '100%', flex: 1, minHeight: 0, overflow: 'hidden' }}>
        <DesignProvider client={client} theme={mode} language={i18n.language} assetBase="/assets/design/" onNavigate={open} features={{ agent: true, git: true, export: true }}>
            <DesignEditor project={project} />
        </DesignProvider>
    </Box>;
}

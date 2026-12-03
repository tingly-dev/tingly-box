import { useTranslation } from 'react-i18next';
import { Alert, Button } from '@mui/material';
import type { MCPWorkspace } from './useMCPWorkspace';

// Load and status notices shared by the Tools and Profiles pages.
export default function MCPWorkspaceAlerts({ ws }: { ws: MCPWorkspace }) {
    const { t } = useTranslation();
    const label = (key: string, fallback: string) => t(`mcp.workspace.${key}`, { defaultValue: fallback });
    return (
        <>
            {ws.error && <Alert severity="error">{ws.error}</Alert>}
            {ws.routeError && (
                <Alert
                    severity="warning"
                    action={
                        <Button disabled={ws.checking} onClick={() => void ws.refreshRoutes()}>
                            {label('retry', 'Retry connection')}
                        </Button>
                    }
                >
                    {label(
                        'statusUnavailable',
                        'Connection status could not be refreshed. Saved settings remain available.'
                    )}{' '}
                    {ws.routeError}
                </Alert>
            )}
        </>
    );
}

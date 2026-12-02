import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
    Accordion,
    AccordionDetails,
    AccordionSummary,
    Alert,
    Button,
    Stack,
    TextField,
    Typography,
} from '@mui/material';
import { ExpandMore } from '@/components/icons';
import WebToolSettingsForm from '../../features/webtools/WebToolSettingsForm';
import AdvisorSettings from './AdvisorSettings';
import MCPSourceEditor from './MCPSourceEditor';
import MCPPasteImport from './MCPPasteImport';
import { connectionPatch } from './workspaceState';
import { isBuiltinSource, isServerToolSource, isServerWebtoolsSource } from './toolPresentation';
import { sourceToFormValue, type MCPRouteSource, type MCPSourceConfig } from '../../features/mcp/types';

// Configuration only: how this server is set up. Whether it runs — the connection
// gate and the per-tool switches — lives on the server's card (MCP Tools / Server
// Tools), so this drawer never duplicates enablement.
export default function MCPSourceWorkspace({
    source,
    route,
    saveSource,
    onDelete,
    onRefresh,
    onReload,
}: {
    source: MCPSourceConfig;
    route?: MCPRouteSource;
    saveSource: (patch: MCPSourceConfig) => Promise<void>;
    onDelete: () => Promise<void>;
    onRefresh: () => Promise<void>;
    /** Re-reads config and routes after the Web Tool settings are saved. */
    onReload?: () => Promise<void>;
}) {
    const { t } = useTranslation();
    const label = (key: string, fallback: string) => t(`mcp.workspace.${key}`, { defaultValue: fallback });
    const [form, setForm] = useState(() => sourceToFormValue(source));
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const advisor = source.transport === 'advisor' || !!source.advisor;
    const webtools = isServerWebtoolsSource(source);
    const serverTool = isServerToolSource(source);
    const [configure, setConfigure] = useState(serverTool || (source.enabled !== false && route?.state !== 'connected'));
    const [confirmDelete, setConfirmDelete] = useState(false);
    const run = async (action: () => Promise<void>) => {
        setBusy(true);
        setError('');
        try {
            await action();
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setBusy(false);
        }
    };
    return (
        <Stack spacing={2.5}>
            <Typography color="text.secondary">
                {serverTool
                    ? label(
                          'serverToolWorkspaceHint',
                          'Configure the service here. Its tool switches are on the Server Tools card; Server Tools run inside model requests and are not offered through MCP profiles.'
                      )
                    : label(
                          'drawerConfigOnly',
                          'This panel edits configuration only. Tool switches are on the server’s card.'
                      )}
            </Typography>
            {error && <Alert severity="error">{error}</Alert>}
            {!serverTool && source.enabled === false && (
                <Alert severity="info">
                    {label('connectionOff', 'This connection is off. Enable it to discover and use its tools.')}
                </Alert>
            )}
            {!serverTool && source.enabled !== false && route?.state !== 'connected' && (
                <Alert severity={route?.state === 'error' ? 'warning' : 'info'}>
                    {route?.state === 'error'
                        ? label(
                              'connectionFailed',
                              'Connection failed. Check the address and authentication, then retry.'
                          )
                        : label('connectionPending', 'This connection needs to be checked or configured.')}
                    <Button disabled={busy} onClick={() => void run(onRefresh)}>
                        {label('retry', 'Retry connection')}
                    </Button>
                </Alert>
            )}
            <Accordion
                expanded={configure}
                onChange={(_, value) => setConfigure(value)}
                disableGutters
                elevation={0}
                sx={{ border: '1px solid', borderColor: 'divider', '&:before': { display: 'none' } }}
            >
                <AccordionSummary expandIcon={<ExpandMore />}>
                    <Typography style={{ fontWeight: 600 }}>
                        {webtools
                            ? label('webtoolsSettings', 'Web tool settings')
                            : advisor
                              ? label('consultationSetup', 'Consultation model')
                              : label('connectionSettings', 'Connection settings')}
                    </Typography>
                </AccordionSummary>
                <AccordionDetails>
                    {webtools ? (
                        <WebToolSettingsForm onSaved={() => void onReload?.()} />
                    ) : advisor ? (
                        <AdvisorSettings advisorSource={source} onSave={(patch) => run(() => saveSource(patch))} />
                    ) : (
                        <Stack spacing={2}>
                            {!form.preset && <MCPPasteImport value={form} onChange={setForm} />}
                            <TextField
                                label={label('connectionName', 'Connection name')}
                                value={form.name}
                                onChange={(e) => setForm({ ...form, name: e.target.value })}
                            />
                            <MCPSourceEditor value={form} onChange={setForm} compact hideEnabled />
                            <Button
                                variant="contained"
                                disabled={busy}
                                onClick={() =>
                                    void run(async () => {
                                        await saveSource(connectionPatch(form));
                                        setConfigure(false);
                                    })
                                }
                            >
                                {label('saveConnection', 'Save connection')}
                            </Button>
                        </Stack>
                    )}
                </AccordionDetails>
            </Accordion>
            {!isBuiltinSource(source) && (
                <Stack spacing={1}>
                    {confirmDelete && (
                        <Alert severity="warning">
                            {label(
                                'deleteHint',
                                'Remove this connection and take its tools out of every profile? Other connections stay in place.'
                            )}
                        </Alert>
                    )}
                    <Button
                        color="error"
                        disabled={busy}
                        onClick={() => {
                            if (!confirmDelete) setConfirmDelete(true);
                            else void run(onDelete);
                        }}
                    >
                        {label(
                            confirmDelete ? 'confirmRemove' : 'removeConnection',
                            confirmDelete ? 'Confirm removal' : 'Remove connection'
                        )}
                    </Button>
                </Stack>
            )}
        </Stack>
    );
}

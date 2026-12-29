import { Box, Paper, Stack, Switch, Typography } from '@mui/material';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import LogExplorer from './LogExplorer';
import { tableCardSx, tableHeaderBarSx, tableTitleSx } from '@tingly/ui/theme/table';
import { controlApi } from '@/services/openapi';

const LogsPage = () => {
    const { t } = useTranslation();
    const [debugMode, setDebugMode] = useState(false);
    const [loadingDebug, setLoadingDebug] = useState(false);

    useEffect(() => {
        const fetchDebugMode = async () => {
            try {
                const data = await controlApi((client, headers) => client.GET('/api/v1/system/logs/level', {headers}));
                if (data?.success !== false) {
                    setDebugMode(data.level === 'debug');
                }
            } catch (error) {
                console.error('Failed to fetch debug mode:', error);
            }
        };

        void fetchDebugMode();
    }, []);

    const handleDebugModeChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
        const newDebugMode = event.target.checked;
        setLoadingDebug(true);
        try {
            const data = await controlApi((client, headers) => client.POST('/api/v1/system/logs/level', {
                headers,
                body: {level: newDebugMode ? 'debug' : 'info'},
            }));
            if (data?.success !== false) {
                setDebugMode(newDebugMode);
            }
        } catch (error) {
            console.error('Failed to set debug mode:', error);
        } finally {
            setLoadingDebug(false);
        }
    };

    return (
        <Paper
            elevation={0}
            sx={{ ...tableCardSx, height: 'calc(100vh - 48px)', display: 'flex', flexDirection: 'column' }}
        >
            {/* The card is the log workspace's frame: tabs, toolbar and table run edge to
                edge inside it (`.design/table-flattening.md`, option C). */}
            <Box sx={{ ...tableHeaderBarSx, flexShrink: 0 }}>
                <Typography variant="h6" sx={tableTitleSx}>{t('layout.logs')}</Typography>
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                    <Typography variant="body2" color="text.secondary">
                        {t('logViewer.debugMode')}
                    </Typography>
                    <Switch
                        size="small"
                        checked={debugMode}
                        onChange={handleDebugModeChange}
                        disabled={loadingDebug}
                        slotProps={{ input: { 'aria-label': t('logViewer.debugMode') } }}
                    />
                </Stack>
            </Box>
            <LogExplorer />
        </Paper>
    );
};

export default LogsPage;

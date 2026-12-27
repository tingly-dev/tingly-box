import { Box, Stack, Tab, Tabs } from '@mui/material';
import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import SystemLogViewer from './SystemLogViewer';
import AgentUsagePanel from '@/features/dashboard/AgentUsagePanel';
import AILogViewer, {
    type ModelRequestDetail,
    type ModelRequestSummary,
    type RequestFilters,
} from './AILogViewer';
import { type TraceDetail } from './RequestJourney';
import { getControlApiClient, getControlApiHeaders } from '@/services/openapi';
import { useScopeApi } from '@/services/scopeApi';

interface LogExplorerProps {
    // One agent's Log (the dialog its page opens): its requests only, plus a
    // Usage tab with today's numbers. Without it, every request (Dashboard → Overview → Logs).
    scenario?: string;
}

type LogTab = 'requests' | 'usage' | 'system';

const LogExplorer = ({ scenario }: LogExplorerProps) => {
    const { t } = useTranslation();
    const [tab, setTab] = useState<LogTab>('requests');
    // A Team's log reads its own requests on /api/v2/teams and has no
    // instance-wide HTTP log (.design/team-remote-hosts.md T2).
    const scope = useScopeApi();
    // A Team reaches a trace through its request; remember which request named it.
    const traceRequest = useRef(new Map<string, string>());

    const getRequests = useCallback(async (params?: RequestFilters) => {
        const result = await scope.listRequests({
            limit: params?.limit,
            scenario: params?.scenario,
            provider: params?.provider,
            status: params?.status,
        }) as {data?: any; response: Response};
        if (!result.response.ok) throw new Error(`HTTP ${result.response.status}`);
        const data = result.data!;
        return { total: data.total || 0, requests: (data.requests || []) as ModelRequestSummary[] };
    }, [scope]);

    const getRequestDetail = useCallback(async (id: string): Promise<ModelRequestDetail | null> => {
        const result = await scope.getRequest(id) as {data?: any; response: Response};
        if (!result.response.ok) {
            if (result.response.status === 404) return null;
            throw new Error(`HTTP ${result.response.status}`);
        }
        const detail = result.data as ModelRequestDetail;
        if (detail?.trace_id) traceRequest.current.set(detail.trace_id, id);
        return detail;
    }, [scope]);

    const getTrace = useCallback(async (traceId: string): Promise<TraceDetail | null> => {
        const requestId = traceRequest.current.get(traceId) ?? '';
        const result = await scope.getRequestTrace(requestId, traceId) as {data?: any; response: Response};
        if (!result.response.ok) {
            // 404 = evicted from the in-memory ring; render as "no longer buffered".
            if (result.response.status === 404) return null;
            throw new Error(`HTTP ${result.response.status}`);
        }
        return result.data as TraceDetail;
    }, [scope]);

    const getSystemLogs = useCallback(
        async (params?: { limit?: number; level?: string; since?: string }) => {
            if (scope.getTeamHTTPLogs) {
                const data = await scope.getTeamHTTPLogs(params?.limit);
                if (!Array.isArray(data?.logs)) throw new Error(data?.error || 'Unable to load team HTTP logs');
                return { total: data.total, logs: data.logs };
            }
            const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
            const result = await client.GET('/api/v1/system/logs', {
                headers,
                params: {query: {limit: params?.limit}},
            });
            if (!result.response.ok) throw new Error(`HTTP ${result.response.status}`);
            const data = result.data!;
            return { total: data.total || 0, logs: data.logs || [] };
        },
        [scope],
    );

    return (
        <Stack sx={{ height: '100%', minHeight: 0 }} spacing={0}>
            <Tabs
                value={tab}
                onChange={(_, v) => setTab(v)}
                aria-label={t('logViewer.views', { defaultValue: 'Log views' })}
                sx={{
                    minHeight: 40,
                    borderBottom: 1,
                    borderColor: 'divider',
                    '& .MuiTab-root': {
                        minWidth: 0,
                        minHeight: 40,
                        px: 2,
                        py: 0.75,
                        textTransform: 'none',
                        fontWeight: 600,
                    },
                }}
            >
                <Tab value="requests" label={t('logViewer.tabs.requests', { defaultValue: 'Model requests' })} />
                {scenario && <Tab value="usage" label={t('logViewer.tabs.usage', { defaultValue: 'Usage' })} />}
                {(scope.instanceWide || scope.getTeamHTTPLogs) && <Tab value="system" label={t('logViewer.tabs.system', { defaultValue: 'HTTP requests' })} />}
            </Tabs>

            {/* Panes stay mounted (filters and expanded rows survive a tab switch). */}
            <Box sx={{ flex: 1, minHeight: 0, pt: 1.5, display: tab === 'requests' ? 'flex' : 'none', flexDirection: 'column' }}>
                <AILogViewer
                    active={tab === 'requests'}
                    getRequests={getRequests}
                    getRequestDetail={getRequestDetail}
                    getTrace={getTrace}
                    scenario={scenario}
                />
            </Box>
            {scenario && tab === 'usage' && (
                <Box sx={{ flex: 1, minHeight: 0, pt: 2, overflow: 'auto' }}>
                    <AgentUsagePanel scenario={scenario} />
                </Box>
            )}
            {(scope.instanceWide || scope.getTeamHTTPLogs) && (
                <Box sx={{ flex: 1, minHeight: 0, pt: 1.5, display: tab === 'system' ? 'flex' : 'none', flexDirection: 'column' }}>
                    <SystemLogViewer active={tab === 'system'} getLogs={getSystemLogs} />
                </Box>
            )}
        </Stack>
    );
};

export default LogExplorer;

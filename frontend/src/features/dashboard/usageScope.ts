// Usage reads of the Dashboard: a Team scope (`team_id`, from identityQuery)
// is member usage, which lives in Team's API (.design/team-remote-hosts.md
// T6); everything else reads /api/v1/usage. Same answers either way.
import api from '@/services/api';
import { teamApi } from '@/services/teamApi';

type Params = Record<string, any>;

export const scopedUsage = {
    stats: (params: Params) =>
        params.team_id ? teamApi.memberUsageStats(params.team_id, params) : api.getUsageStats(params),
    timeSeries: (params: Params) =>
        params.team_id ? teamApi.memberUsageTimeSeries(params.team_id, params) : api.getUsageTimeSeries(params),
    performance: (params: Params, signal?: AbortSignal) =>
        params.team_id ? teamApi.memberUsagePerformance(params.team_id, params, signal) : api.getUsagePerformance(params, signal),
    records: (params: Params) =>
        params.team_id ? teamApi.memberUsageRecords(params.team_id, params) : api.getUsageRecords(params),
};

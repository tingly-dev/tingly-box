import { lastAgentPath, rememberAgentPath } from '@/features/scenario/lastAgent';
import type { PowerUpFlag, PowerUpFlagValues } from '@/features/powerUps/flags';

const storageKey = 'layout.lastPage';

// Only stable destinations. A detail that depends on a query, a remote
// connection or a removable resource reopens at its menu instead.
const pages = new Set([
    '/help', '/bench', '/agent/team', '/agent/team/keys', '/mcp/tools',
    '/credentials', '/credentials/system', '/credentials/tools', '/credentials/virtual-models',
    '/system', '/system/develop', '/system/experimental', '/access-control',
    '/dashboard/logs', '/dashboard/users', '/dashboard/quota-history',
    '/image/playground', '/image/idea-to-prompt', '/image/to-prompt', '/image/library', '/image/api',
    '/bots/overview', '/bots/telegram', '/bots/feishu', '/bots/lark', '/bots/dingtalk',
    '/bots/weixin', '/bots/wecom', '/bots/qq',
]);
const gated = new Map<string, PowerUpFlag>([
    ['/workspace', 'projects'], ['/projects', 'projects'],
    ['/design', 'design'], ['/design/trash/list', 'design'],
    ['/guardrails', 'guardrails'], ['/guardrails/groups', 'guardrails'],
    ['/guardrails/rules', 'guardrails'], ['/guardrails/history', 'guardrails'],
    ['/prompt/skill', 'skill_ide'],
]);

function destination(path: string) {
    if (pages.has(path) || gated.has(path)) return path;
    if (/^\/dashboard\/(today|yesterday|3d|7d|30d|90d)$/.test(path)) return path;
    if (/\/(new|im)$/.test(path)) return;
    if (/^\/(projects|remote-hosts)\/[^/]+$/.test(path)) return '/workspace';
    if (/^\/design\/[^/]+$/.test(path)) return '/design';
    if (/^\/image\/profile\/[^/]+$/.test(path)) return '/image/playground';
    if (/^\/mcp\/profile\/[^/]+$/.test(path)) return '/mcp/tools';
    if (/^\/agent\/team\/[^/]+$/.test(path)) return '/agent/team';
    if (/^\/dashboard\/users\/[^/]+$/.test(path)) return '/dashboard/users';
}

export function rememberPage(pathname: string) {
    // Gateway keeps its own history even when another menu is the landing.
    try {
        if (rememberAgentPath(pathname)) {
            localStorage.removeItem(storageKey);
            return;
        }
        const page = destination(pathname);
        if (page) localStorage.setItem(storageKey, page);
    } catch {
        // Storage is optional.
    }
}

export function lastPage(flags: PowerUpFlagValues, loading: boolean) {
    let saved: string | null;
    try {
        saved = localStorage.getItem(storageKey);
    } catch {
        return lastAgentPath();
    }
    if (!saved || destination(saved) !== saved) return lastAgentPath();
    const required = gated.get(saved);
    if (!required) return saved;
    if (loading) return null;
    return flags[required] ? saved : lastAgentPath();
}

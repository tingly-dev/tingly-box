// Gateway remembers its last configuration independently of the app's landing.
import { localStore } from '@/utils/browserStorage';
import { SCENARIOS, getHiddenScenarios } from './scenarioRegistry';

const STORAGE_KEY = 'agent.lastPath';
const PROFILE_PATH = /^\/agent\/claude_code\/profile\/[^/]+$/;

// Only client and API configurations are landing pages. Visiting Team or
// MCP in Gateway does not replace the last agent configuration.
const agentScenarioOf = (path: string) =>
    PROFILE_PATH.test(path)
        ? SCENARIOS.find((s) => s.id === 'claude_code')
        : SCENARIOS.find((s) => s.path === path && s.path.startsWith('/agent/') && s.id !== 'team');

export function rememberAgentPath(path: string): boolean {
    return !!agentScenarioOf(path) && localStore.set(STORAGE_KEY, path);
}

/** Last agent page if still shown in the sidebar, else the first shown one. */
export function lastAgentPath(): string {
    const hidden = getHiddenScenarios();
    const saved = localStore.get(STORAGE_KEY);
    const savedScenario = saved ? agentScenarioOf(saved) : undefined;
    if (saved && savedScenario && !hidden.has(savedScenario.id)) return saved;
    const first = SCENARIOS.find((s) => s.path.startsWith('/agent/') && s.id !== 'team' && !hidden.has(s.id));
    return first?.path ?? '/agent/claude_code';
}

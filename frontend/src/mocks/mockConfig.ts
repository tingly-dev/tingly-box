// Mock-mode-only overrides for first-run UI (onboarding guides, tours…)
// that pop up unprompted. Left alone, they're exactly what a real new user
// should see — but a screenshot/E2E script hits a fresh browser context on
// every run, so without this every single run looks like day one and the
// guide dialog steals focus and blocks clicks.
//
// Default in mock mode: OFF for a general user, who has seen them all long
// ago; ON for a new user (?mockData=newcomer). Automation gets a quiet app by
// default and never needs to know these dialogs exist. A test that specifically wants
// to exercise the first-run experience opts back in per-run via a query
// param — no code change, no shared state between runs.
//
//   ?mockOnboarding=on   force the guide to show, as if never seen
//   ?mockOnboarding=off  force it to stay hidden (the default — this param
//                        only needs to be spelled out when a page or a
//                        prior run left it in the "seen" state and a test
//                        wants to explicitly assert the off state)
//
// It covers every key in FIRST_RUN_SEEN_KEYS (utils/onboardingFlags.ts): the
// routing guide, the layout's one-time tips, the image profile intro and the
// Workspace IM hint. Adding another first-run flow later: give it its own
// localStorage key there and add it to that list — the query
// param namespace (`mockOnboarding`) is shared, so keep this a single flag
// for now rather than inventing per-flow param names ahead of need.
//
// Data profile — what the backend "has". The guide flag above only decides
// whether first-run dialogs pop; it says nothing about data, so a "new user"
// screenshot still showed 16 credentials and routed rules. The data profile
// covers the other half:
//
//   ?mockData=populated  "General user": someone who has used the app for a
//                        while — the full demo data set (the default).
//   ?mockData=newcomer   "New user": a fresh install. Nothing the user adds
//                        exists yet (credentials, quota, usage, history,
//                        projects, bots, teams, image library…); what a real
//                        install ships with stays (built-in rules, with no
//                        services). For checking that every page lands
//                        sensibly before the user has added anything. Also
//                        turns the first-run guides on, unless
//                        ?mockOnboarding=off says otherwise.
//
// The profile is saved in localStorage, so in-app navigation, reloads and new
// tabs stay in the chosen world. The dev-only switch under Quota in the
// activity bar (layout/MockProfileSwitch.tsx) flips it; ?mockData=… does too.
// The populated data is the one data set: the newcomer profile empties it
// where it is defined (`populatedOnly`, `isMockNewcomer`), it is not a copy.
import { FIRST_RUN_SEEN_KEYS } from '@/utils/onboardingFlags';

export type MockOnboardingMode = 'on' | 'off';
export type MockDataProfile = 'populated' | 'newcomer';

const QUERY_PARAM = 'mockOnboarding';
const DATA_PARAM = 'mockData';
const DATA_STORAGE_KEY = 'tb.mockDataProfile';

export const MOCK_DATA_PROFILES: MockDataProfile[] = ['newcomer', 'populated'];

export function resolveMockDataProfile(search: string = window.location.search): MockDataProfile {
    const fromQuery = new URLSearchParams(search).get(DATA_PARAM);
    if (fromQuery === 'newcomer' || fromQuery === 'populated') {
        try {
            localStorage.setItem(DATA_STORAGE_KEY, fromQuery);
        } catch {
            // Storage unavailable — the profile then lasts for this load only.
        }
        return fromQuery;
    }
    try {
        return localStorage.getItem(DATA_STORAGE_KEY) === 'newcomer' ? 'newcomer' : 'populated';
    } catch {
        return 'populated';
    }
}

export const isMockNewcomer = (): boolean => resolveMockDataProfile() === 'newcomer';

// The populated seed, or nothing for a newcomer.
export const populatedOnly = <T,>(items: T[]): T[] => (isMockNewcomer() ? [] : items);

// Saves the profile and reloads: the handlers read it once, when they load.
// The query param is dropped so it cannot win over the new choice.
export function switchMockDataProfile(profile: MockDataProfile): void {
    const url = new URL(window.location.href);
    url.searchParams.delete(DATA_PARAM);
    url.searchParams.delete(QUERY_PARAM);
    try {
        localStorage.setItem(DATA_STORAGE_KEY, profile);
    } catch {
        // Storage unavailable — carry the choice in the URL instead.
        url.searchParams.set(DATA_PARAM, profile);
    }
    window.location.assign(url.toString());
}

export function resolveMockOnboardingMode(search: string): MockOnboardingMode {
    const explicit = new URLSearchParams(search).get(QUERY_PARAM);
    if (explicit === 'on' || explicit === 'off') return explicit;
    // A newcomer is exactly who the first-run guides are for.
    return resolveMockDataProfile(search) === 'newcomer' ? 'on' : 'off';
}

// Runs once at mock app boot, before React mounts — so by the time a guide's
// own auto-open effect checks localStorage, the answer is already the one
// this run asked for.
export function applyMockOnboardingOverride(search: string = window.location.search): void {
    const mode = resolveMockOnboardingMode(search);
    try {
        for (const key of FIRST_RUN_SEEN_KEYS) {
            if (mode === 'on') localStorage.removeItem(key);
            else localStorage.setItem(key, '1');
        }
    } catch {
        // Storage unavailable — nothing to override, the guide's own effect
        // already treats that case as "skip rather than risk re-opening".
    }
}

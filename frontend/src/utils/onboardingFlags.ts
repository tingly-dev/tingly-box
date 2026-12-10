// The localStorage keys a first-run guide uses to record "the user has
// already seen this, don't auto-open it again". Each key is the single
// source of truth shared between the guide's own auto-open effect and the
// mock-mode test override that pre-seeds/clears it (see
// mocks/mockConfig.ts) — defining it in one place is what keeps the two
// from drifting apart if the key name ever changes.

// TemplatePage.tsx: the Direct routing guide that auto-opens once per user
// the first time they land on a populated routing page.
export const ROUTING_GUIDE_SEEN_KEY = 'tb.routingGuideAutoShown';

// One-time callouts (useOneTimeTip). ActivityBar: Workspace, and Power-ups
// (they moved off the /agent page into the user menu's submenu). Layout: the
// eye in the Agent sidebar header, and the Team power-up.
export const WORKSPACE_TIP_KEY = 'layout.workspaceTip.dismissed';
export const POWER_UPS_TIP_KEY = 'layout.powerUpsTip.dismissed';
export const AGENT_VISIBILITY_TIP_KEY = 'layout.agentVisibilityTip.dismissed';
export const TEAM_POWER_TIP_KEY = 'layout.teamPowerTip.dismissed';

// ImageGenPlaygroundCard.tsx: the profile intro above the playground.
export const IMAGE_PROFILE_INTRO_SEEN_KEY = 'tingly.imageProfile.introSeen';

// @tingly/projects (utils/imHint.ts): the Workspace home's IM hint, once done.
// Owned by that package; named here only so mock mode can seed it.
const WORKSPACE_IM_HINT_DONE_KEY = 'tingly-project.workspace.imHintDone';

// Every first-run flag whose value '1' means "seen": mock mode sets them all
// for a general user and clears them for a new one (mocks/mockConfig.ts).
export const FIRST_RUN_SEEN_KEYS = [
    ROUTING_GUIDE_SEEN_KEY,
    WORKSPACE_TIP_KEY,
    POWER_UPS_TIP_KEY,
    AGENT_VISIBILITY_TIP_KEY,
    TEAM_POWER_TIP_KEY,
    IMAGE_PROFILE_INTRO_SEEN_KEY,
    WORKSPACE_IM_HINT_DONE_KEY,
];

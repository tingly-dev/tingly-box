// The power-up flags: the `_global` on/off switches the gear's Power-ups menu
// and System → Experimental both show. One entry per backend
// `constant.KnownExtensionBoolFlags` key (internal/constant/flag.go), in the
// order both lists show them. Kept apart from registry.tsx (icons, labels) so
// FeatureFlagsContext can read the keys without loading any UI.
// How to add one: .design/power-ups.md.
export const POWER_UP_FLAGS = ['projects', 'remote_hosts', 'team_remote_hosts', 'design', 'infer', 'guardrails', 'skill_ide'] as const;

export type PowerUpFlag = typeof POWER_UP_FLAGS[number];

export type PowerUpFlagValues = Record<PowerUpFlag, boolean>;

export const allPowerUpFlags = (value: boolean): PowerUpFlagValues =>
    Object.fromEntries(POWER_UP_FLAGS.map((key) => [key, value])) as PowerUpFlagValues;

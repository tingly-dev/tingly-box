// Public modules of the routing domain (.design/frontend-refactor.md §5): the files other domains
// and shared code may import, directly by path (`@/features/routing/<module>`). Everything else in
// this folder is internal; scripts/check-feature-boundaries.mjs enforces it. This file is a list,
// not a barrel: nothing imports it.
export const publicModules = [
    'PluginFeatures',
    'RoutingGraphTypes',
    'RuleCard',
    'limits/AccountLimitsSection',
    'limits/LimitsEditor',
    'limits/PolicyLimitsDialog',
    'limits/TeamLimitsDialog',
    'limits/usePolicyDraft',
    'nodes/ActionAddNode',
    'rule-card/FlagCatalogDialog',
    'rule-card/RulePluginsCard',
    'rule-card/codexCompact',
    'rule-card/flagHelpers',
    'rule-card/modelNameUtils',
    'rule-card/ruleUpdatePayload',
    'rule-card/utils',
    'tier/EntryGuideDialog',
    'tier/GuideLanguageToggle',
    'tier/TierGuideDialog',
] as const;

// Public modules of the scenario domain (.design/frontend-refactor.md §5): the files other domains
// and shared code may import, directly by path (`@/features/scenario/<module>`). Everything else in
// this folder is internal; scripts/check-feature-boundaries.mjs enforces it. This file is a list,
// not a barrel: nothing imports it.
export const publicModules = [
    'ScenarioPageContext',
    'components/AgentAccessSection',
    'components/AgentStatusRow',
    'components/DuplicateDialog',
    'components/ProviderConfigCard',
    'components/ScenarioCardHeader',
    'components/ScenarioPageSkeleton',
    'components/TemplatePage',
    'hooks/useAgentObservation',
    'hooks/useRuleManagement',
    'hooks/useScenarioPageInternal',
    'hooks/useTemplatePageRules',
    'lastAgent',
    'scenarioRegistry',
] as const;

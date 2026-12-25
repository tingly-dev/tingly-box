// Public modules of the logs domain (.design/frontend-refactor.md §5): the files other domains
// and shared code may import, directly by path (`@/features/logs/<module>`). Everything else in
// this folder is internal; scripts/check-feature-boundaries.mjs enforces it. This file is a list,
// not a barrel: nothing imports it.
export const publicModules = [
    'ScenarioLogDialog',
] as const;

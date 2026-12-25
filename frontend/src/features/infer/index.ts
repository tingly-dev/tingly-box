// Public modules of the infer domain (.design/frontend-refactor.md §5,
// .design/infer-extension.md §0.3): the files other domains and shared code
// may import, directly by path (`@/features/infer/<module>`). This file is a
// list, not a barrel: nothing imports it.
export const publicModules = [
    // Read by the Infer card in Model Select.
    'format',
    'inferApi',
    'jobStore',
    'useInferCatalog',
    // The corner progress panel Layout keeps mounted while Infer is on (lazy).
    'InferJobsPanel',
] as const;

// @tingly/projects/transcript: an agent session's transcript, as a model and
// as the components that render it. Props only — the host (Projects'
// thread and session pages) loads the entries and answers requests; nothing here calls an
// API. Strings (projects.transcript.*) ship in ./locales; the host merges them
// into its i18n bundle (import @tingly/projects/transcript/locales/<lang>).

export type { TaskEvent, TaskState, TranscriptEntry } from './model';
export {
    approvalSubject, askQuestions, blockAttachments, buildTranscript, foldTasks,
    formatTokens, todoGroups, toolSummary,
} from './model';
export type { TrajectoryAnchor } from './trajectoryRows';
export type { AttachmentsComponent, SubagentSteps } from './context';
export { TranscriptHostProvider } from './context';
export { default as Transcript, PendingRequestCard, SubagentFocus, ChecklistCard } from './Transcript';
export type { Respond } from './Transcript';
export { CardHeader, CardTime } from './CardHeader';
export { default as Trajectory } from './Trajectory';
export { breaksConfig } from './breaks';
export { splitQuote } from './citedQuote';
export { MessageQuote, QuoteList } from './CitedQuotes';

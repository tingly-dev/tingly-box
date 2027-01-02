// @tingly/transcript: an agent session's record, as a model and as the
// components that render it. Props only — the host (Projects' thread and
// session pages, Tingly Design's chat) loads the entries and answers requests;
// nothing here calls an API. Strings (projects.transcript.*, in the host's
// default namespace) ship in ./locales; the host merges them into its i18n
// bundle (import @tingly/transcript/locales/<lang>). See README.md.

export type { Delivery, TaskEvent, TaskState, TranscriptAttachment, TranscriptEntry } from './model';
export {
    approvalSubject, askQuestions, blockAttachments, buildTranscript, foldTasks,
    formatTokens, todoGroups, toolSummary,
} from './model';
export type { TrajectoryAnchor } from './trajectoryRows';
export type { AttachmentsComponent, CodeBlockComponent, DraftStorage, MessageActionComponent, SubagentSteps } from './context';
export { TranscriptHostProvider, createMemoryDraftStorage } from './context';
export type { MessageDetail } from './messageDetail';
export { default as Transcript, PendingRequestCard, SubagentFocus, ChecklistCard, CommandCard, TimeDivider, useDayRollover } from './Transcript';
export { timeMarks, type TimeMark } from './timeMarks';
export type { Respond } from './Transcript';
export { CardHeader, CardTime } from './CardHeader';
export { default as Trajectory } from './Trajectory';
export { default as Markdown, preloadMarkdown } from './Markdown';
export { CodeBlock, preloadCodeBlock } from './CodeBlock';
export { ReferenceProvider, type ReferenceHost } from './ReferenceLink';
export { noteServerDate, serverNow } from './serverClock';
export { breaksConfig } from './breaks';
export { splitQuote } from './citedQuote';
export { MessageQuote, QuoteList } from './CitedQuotes';

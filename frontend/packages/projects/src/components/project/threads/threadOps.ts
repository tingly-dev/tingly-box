// What a thread page does to its thread. Every thread is addressed the same
// way, by id under /threads (.design/projects-sessions.md): a project's worker
// thread, a project's main thread and a folder thread differ only in what the
// page offers, never in the route.
import { api, unwrap, type Attachment, type CleanupReport, type Thread } from '../../../client';
import type { SendMode } from '../../Composer';

export interface ThreadOps {
    /** mode is only set when the user chose how to send while a turn runs; the default joins the turn. */
    send: (content: string, attachments?: Attachment[], mode?: SendMode) => Promise<unknown>;
    /** Takes back a message held for after the running turn. */
    unqueue: (id: string) => Promise<unknown>;
    /** Takes back every message of the user's waiting behind the running turn; resolves with their text, oldest first. */
    clearQueue: () => Promise<string[]>;
    /** Adds a held message to the running turn now (the model reads it at its next step); rejects with why it could not. */
    insertQueued: (id: string) => Promise<unknown>;
    /** Stops the running turn and answers a held message in a new turn right away; rejects with why it could not. */
    interruptQueued: (id: string) => Promise<unknown>;
    respond: (requestId: string, allow: boolean, remember: boolean, answer?: string, answers?: Record<string, string>) => Promise<unknown>;
    stop: () => Promise<unknown>;
    /** Re-run the failed turn: the agent resumes it from its own transcript. */
    retry: () => Promise<unknown>;
    /** Resolve the thread; it stays readable and can be reopened. */
    restart: () => Promise<unknown>;
    finish: () => Promise<unknown>;
    reopen: () => Promise<unknown>;
    archiveSession: () => Promise<unknown>;
    restoreSession: () => Promise<unknown>;
    /** What archive (or delete, once archived) would free right now. */
    cleanup: () => Promise<CleanupReport>;
    /** Delete an archived thread for good; force needs the branch name back. */
    deleteThread: (force?: boolean, confirmBranch?: string) => Promise<unknown>;
    /** Release a folder thread to a terminal: the command that resumes it. */
    handoff: () => Promise<string>;
    /** Fork the thread: a new thread whose session is a copy of this one's; the fork comes back. */
    fork: () => Promise<Thread>;
    /** Rename the thread; the renamed thread comes back. */
    setTitle: (title: string) => Promise<unknown>;
    /** When a question with a suggested answer is answered without the user. */
    setAutoAnswer: (mode: string) => Promise<unknown>;
}

export function threadOps(id: string): ThreadOps {
    const path = { params: { path: { id } } };
    return {
        send: (content, attachments, mode) => unwrap(api.POST('/api/v1/projects/threads/{id}/messages', { ...path, body: { content, attachments: attachments?.map((a) => a.path), mode } })),
        unqueue: (qid) => unwrap(api.DELETE('/api/v1/projects/threads/{id}/queue/{qid}', { params: { path: { id, qid } } })),
        clearQueue: async () => (await unwrap(api.DELETE('/api/v1/projects/threads/{id}/queue', path))).returned ?? [],
        insertQueued: (qid) => unwrap(api.POST('/api/v1/projects/threads/{id}/queue/{qid}/insert', { params: { path: { id, qid } } })),
        interruptQueued: (qid) => unwrap(api.POST('/api/v1/projects/threads/{id}/queue/{qid}/interrupt', { params: { path: { id, qid } } })),
        respond: (request_id, allow, remember, answer, answers) => unwrap(api.POST('/api/v1/projects/threads/{id}/respond', {
            ...path, body: { request_id, allow, scope: remember ? 'thread' : 'once', answer: answer || undefined, answers: answers && Object.keys(answers).length ? answers : undefined },
        })),
        stop: () => unwrap(api.POST('/api/v1/projects/threads/{id}/stop', path)),
        retry: () => unwrap(api.POST('/api/v1/projects/threads/{id}/retry', path)),
        finish: () => unwrap(api.POST('/api/v1/projects/threads/{id}/resolve', path)),
        restart: () => unwrap(api.POST('/api/v1/projects/threads/{id}/restart', path)),
        reopen: () => unwrap(api.POST('/api/v1/projects/threads/{id}/reopen', path)),
        archiveSession: () => unwrap(api.POST('/api/v1/projects/threads/{id}/archive', path)),
        restoreSession: () => unwrap(api.POST('/api/v1/projects/threads/{id}/restore', path)),
        cleanup: async () => (await unwrap(api.GET('/api/v1/projects/threads/{id}/cleanup', path))).report,
        deleteThread: (force, confirm_branch) => unwrap(api.DELETE('/api/v1/projects/threads/{id}', { ...path, body: { force, confirm_branch } })),
        handoff: async () => (await unwrap(api.POST('/api/v1/projects/threads/{id}/handoff', path))).command,
        fork: () => unwrap(api.POST('/api/v1/projects/threads/{id}/fork', path)),
        setTitle: (title) => unwrap(api.PUT('/api/v1/projects/threads/{id}/title', { ...path, body: { title } })),
        setAutoAnswer: (auto_answer) => unwrap(api.PUT('/api/v1/projects/threads/{id}/auto-answer', { ...path, body: { auto_answer } })),
    };
}

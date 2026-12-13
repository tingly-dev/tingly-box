import { useEffect, useState } from 'react';
import { Alert, Button, Dialog, DialogActions, DialogContent, Skeleton, TextField, Typography, Box } from '@mui/material';
import { DialogHeader } from '@tingly/ui';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type MergeDraft, type StackPreview, type Thread, type ThreadLink } from '../../client';
import { useNotify } from '../../hooks/useNotify';
import { readLocal, writeLocal } from '../../utils/storage';
import { Merge, PullRequest } from '../icons';
import { ChoiceList, type Choice } from '../im/ChoiceList';
import { colorOf, linkParts } from './linkView';

export type MergeMethod = 'squash' | 'merge_request';

const METHODS: MergeMethod[] = ['squash', 'merge_request'];
const methodKey = (projectId: string) => `merge-method.${projectId}`;

/** The method this project last used; a squash until one was chosen. */
export function rememberedMethod(projectId: string): MergeMethod {
    const saved = readLocal(methodKey(projectId));
    return METHODS.find((m) => m === saved) ?? 'squash';
}

/** The open PR of the thread's own branch, if its tools or an earlier merge request opened one. */
export function openMergeRequest(thread: Thread) {
    return (thread.links ?? []).find((l) => l.kind === 'pr' && l.state === 'open' && l.head === thread.branch);
}

/** The squash commit's words, as `gh pr merge` takes them: the PR's title and its number, and its description. */
export const squashTitle = (title: string, number: number) => `${title} (#${number})`;

/**
 * How a thread's branch is merged: squashed into its base on GitHub, or
 * offered as a PR from the pushed branch. Exactly these two, the last pick
 * remembered per project. The words start from the PR's own (read from GitHub
 * now) or, before there is a PR, from the branch's commits, the way
 * `gh pr create --fill` takes them; every field can be edited.
 */
export function MergeDialog(props: { thread: Thread; open: boolean; onClose: () => void; onMerged: () => void }) {
    const pr = openMergeRequest(props.thread);
    // A PR on another PR's branch, or in a GitHub stack, merges as the stack up to it: the plain squash would land it in the branch below, or GitHub refuses it.
    if (pr && (pr.stack || (pr.base && pr.base !== props.thread.base_branch))) {
        return <StackMergeDialog threadId={props.thread.id} repo={pr.repo} number={pr.number} open={props.open} onClose={props.onClose} onMerged={props.onMerged} />;
    }
    return <ThreadMergeDialog {...props} />;
}

function ThreadMergeDialog({ thread, open, onClose, onMerged }: { thread: Thread; open: boolean; onClose: () => void; onMerged: () => void }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [method, setMethod] = useState<MergeMethod>('squash');
    const [draft, setDraft] = useState<MergeDraft | null>(null);
    const [title, setTitle] = useState('');
    const [body, setBody] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const existing = openMergeRequest(thread);
    // With an open PR a squash words the commit; without one the fields word the PR it will open (and so the commit).
    const wordsCommit = method === 'squash' && !!draft?.number;

    useEffect(() => {
        if (!open) return;
        setMethod(rememberedMethod(thread.project_id));
        setError(null);
        setDraft(null);
        let live = true;
        unwrap(api.GET('/api/v1/threads/{id}/merge/draft', { params: { path: { id: thread.id } } }))
            .then((d) => { if (live) setDraft(d); })
            // A draft that cannot be read must not block the merge: the thread's own title starts it.
            .catch(() => { if (live) setDraft({ number: 0, source: 'commits', title: thread.title, body: '' }); });
        return () => { live = false; };
    }, [open, thread.id, thread.project_id, thread.title]);

    useEffect(() => {
        if (!draft) return;
        setTitle(wordsCommit ? squashTitle(draft.title, draft.number) : draft.title);
        setBody(draft.body);
    }, [draft, wordsCommit]);

    const choices: Choice[] = [
        { key: 'squash', lead: <Merge sx={{ fontSize: 22, color: 'text.secondary' }} />, title: t('thread.merge.squash'), subtitle: t('thread.merge.squashHint', { base: thread.base_branch }) },
        { key: 'merge_request', lead: <PullRequest sx={{ fontSize: 22, color: 'text.secondary' }} />, title: t('thread.merge.mr'), subtitle: t('thread.merge.mrHint', { base: thread.base_branch }) },
    ];

    const submit = async () => {
        setBusy(true);
        setError(null);
        try {
            const message = body.trim() ? `${title.trim()}\n\n${body.trim()}` : title.trim();
            const req = wordsCommit ? { method, message } : method === 'squash' || !existing ? { method, title, body } : { method };
            await unwrap(api.POST('/api/v1/threads/{id}/merge', { params: { path: { id: thread.id } }, body: req }));
            writeLocal(methodKey(thread.project_id), method);
            notify(method === 'squash'
                ? t('thread.merged', { branch: thread.branch, base: thread.base_branch })
                : t(existing ? 'thread.merge.mrKept' : 'thread.merge.mrOpened', { branch: thread.branch, base: thread.base_branch }), 'success');
            onMerged();
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    const fields = method === 'squash' || !existing;
    const canSubmit = !!draft && (!fields || title.trim() !== '');
    return (
        <Dialog open={open} onClose={busy ? undefined : onClose} maxWidth="sm" fullWidth aria-labelledby="merge-title">
            <DialogHeader titleId="merge-title" title={t('thread.merge.title')} closeLabel={t('common.close')} onClose={onClose} closeDisabled={busy} />
            <DialogContent sx={{ pt: 0.5 }}>
                <ChoiceList items={choices} value={method} onChange={(k) => setMethod(k as MergeMethod)} label={t('thread.merge.title')} />
                <Box sx={{ mt: 2, display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                    {!draft && <Skeleton variant="rounded" height={120} />}
                    {draft && fields && (
                        <>
                            <TextField label={t(wordsCommit ? 'thread.merge.commitTitle' : 'thread.merge.prTitle')} value={title} onChange={(e) => setTitle(e.target.value)} fullWidth size="small" />
                            <TextField label={t(wordsCommit ? 'thread.merge.commitBody' : 'thread.merge.prBody')} value={body} onChange={(e) => setBody(e.target.value)} multiline minRows={3} maxRows={8} fullWidth size="small" />
                            <Typography variant="caption" color="text.secondary">{t(`thread.merge.from.${draft.source}`, { number: draft.number })}</Typography>
                        </>
                    )}
                    {method === 'merge_request' && existing && (
                        <Alert severity="info">{t('thread.merge.mrExisting', { number: existing.number })}</Alert>
                    )}
                    <Typography variant="caption" color="text.secondary">
                        {t(method === 'squash' ? 'thread.merge.squashNote' : 'thread.merge.mrNote', { branch: thread.branch, base: thread.base_branch })}
                    </Typography>
                    {error && <Alert severity="error">{error}</Alert>}
                </Box>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit" disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" startIcon={method === 'squash' ? <Merge /> : <PullRequest />} disabled={busy || !canSubmit} onClick={() => void submit()}>
                    {method === 'squash' ? t('thread.merge.doSquash') : t(existing ? 'thread.merge.doPush' : 'thread.merge.doOpen')}
                </Button>
            </DialogActions>
        </Dialog>
    );
}

type StackMethod = 'squash' | 'merge';

/**
 * The confirm of a stack merge (projects/.design/stacked-prs.md): the Merge
 * dialog's look, with the PRs that land on the stack's base bottom first, the
 * ones above that stay open, and the merge itself through GitHub's async
 * endpoint, all or none. A chain GitHub has not linked is linked first.
 */
export function StackMergeDialog({ threadId, repo, number, open, onClose, onMerged }: { threadId: string; repo: string; number: number; open: boolean; onClose: () => void; onMerged: () => void }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [method, setMethod] = useState<StackMethod>('squash');
    const [preview, setPreview] = useState<StackPreview | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [unread, setUnread] = useState<string | null>(null);

    useEffect(() => {
        if (!open) return;
        setError(null);
        setUnread(null);
        setPreview(null);
        let live = true;
        unwrap(api.GET('/api/v1/threads/{id}/prs/{number}/stack', { params: { path: { id: threadId, number }, query: { repo } } }))
            .then((p) => { if (live) setPreview(p); })
            .catch((e: Error) => { if (live) setUnread(e.message); });
        return () => { live = false; };
    }, [open, threadId, repo, number]);

    const base = preview?.base ?? '';
    const lands = (preview?.prs ?? []).filter((p) => p.lands);
    const above = (preview?.prs ?? []).filter((p) => !p.lands && p.state === 'open');
    const choices: Choice[] = [
        { key: 'squash', lead: <Merge sx={{ fontSize: 22, color: 'text.secondary' }} />, title: t('thread.merge.stack.squash'), subtitle: t('thread.merge.stack.squashHint', { base }) },
        { key: 'merge', lead: <Merge sx={{ fontSize: 22, color: 'text.secondary' }} />, title: t('thread.merge.stack.merge'), subtitle: t('thread.merge.stack.mergeHint', { base }) },
    ];

    const submit = async () => {
        setBusy(true);
        setError(null);
        try {
            const res = await unwrap(api.POST('/api/v1/threads/{id}/prs/{number}/merge-stack', { params: { path: { id: threadId, number } }, body: { repo, method } }));
            if (res.status === 'failed') {
                setError(t('thread.merge.stack.failed', { reason: res.message || '' }));
                return;
            }
            if (res.status === 'merged') notify(t('thread.merge.stack.merged', { count: (res.merged ?? []).length || lands.length, base }), 'success');
            else notify(t(res.status === 'enqueued' ? 'thread.merge.stack.enqueued' : 'thread.merge.stack.pending', { base }), 'info');
            onMerged();
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    // A stack entry read as a link, for the words its row would say.
    const asLink = (p: StackPreview['prs'][number]) => ({ ...p, kind: 'pr', repo } as unknown as ThreadLink);
    return (
        <Dialog open={open} onClose={busy ? undefined : onClose} maxWidth="sm" fullWidth aria-labelledby="stack-merge-title">
            <DialogHeader titleId="stack-merge-title" title={t('thread.merge.stack.title', { number })} closeLabel={t('common.close')} onClose={onClose} closeDisabled={busy} />
            <DialogContent sx={{ pt: 0.5 }}>
                <ChoiceList items={choices} value={method} onChange={(k) => setMethod(k as StackMethod)} label={t('thread.merge.stack.title', { number })} />
                <Box sx={{ mt: 2, display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                    {!preview && !unread && <Skeleton variant="rounded" height={96} />}
                    {unread && <Alert severity="error">{t('thread.merge.stack.unread', { error: unread })}</Alert>}
                    {preview && (
                        <Box>
                            <Typography variant="caption" color="text.secondary">{t('thread.merge.stack.lands', { base })}</Typography>
                            <Box component="ol" sx={{ m: 0, mt: 0.5, pl: 2.5 }}>
                                {lands.map((p) => (
                                    <Box component="li" key={p.number} sx={{ typography: 'body2' }}>
                                        #{p.number} {p.title}
                                        {linkParts(asLink(p), t).slice(1).map((part) => <Box key={part.text} component="span" sx={{ ml: 0.75, color: (theme) => colorOf(theme, part.tone) }}>{part.text}</Box>)}
                                    </Box>
                                ))}
                            </Box>
                            {above.length > 0 && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>{t('thread.merge.stack.above', { list: above.map((p) => `#${p.number}`).join(', '), base })}</Typography>}
                        </Box>
                    )}
                    {preview && preview.stack_number === 0 && <Alert severity="info">{t('thread.merge.stack.link')}</Alert>}
                    <Typography variant="caption" color="text.secondary">{t('thread.merge.stack.note', { base })}</Typography>
                    {error && <Alert severity="error">{error}</Alert>}
                </Box>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit" disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" startIcon={<Merge />} disabled={busy || !preview || lands.length === 0} onClick={() => void submit()}>
                    {t('thread.merge.stack.do', { count: lands.length })}
                </Button>
            </DialogActions>
        </Dialog>
    );
}

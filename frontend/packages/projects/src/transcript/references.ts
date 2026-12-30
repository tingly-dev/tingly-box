// What a message's text refers to: a thread of this project, or an issue or PR
// on GitHub. Every rule for reading "#13", "PR #12" or "acme/app#7" lives
// here, so a change of syntax (threads as "T13", say) touches only this file
// and its tests. The rules and why: projects/.design/chat-references.md.
//
// The rules, in short:
// - owner/repo#N is that repository's issue or PR.
// - "PR #N", "PR#N", "pull request #N" and "issue #N" are the item #N the
//   message itself links to (by URL), else the one a thread of the project
//   recorded (in the repository in focus first, else in the one repository it
//   was recorded in: a thread on one repository may open a PR in another),
//   else #N of the repository the message is about (the thread's, else the
//   project's only one).
// - "thread #N" / "线程 #N", "#N <its title>" and "#N <its id prefix>" are
//   thread N of this project, when it exists.
// - A bare "#N" is plain text, unless a thread of the project recorded an issue
//   or PR #N (in one repository only): GitHub's own text (commit titles,
//   "(#2994)") writes PRs that way, so a bare number is never taken for a thread.
// - Nothing links inside code, inside a word ("abc#1"), in an entity ("&#123;")
//   or a colour ("#12ab").

import { splitLibraryPaths } from './libraryPaths';

/** A thread of the project, as the index needs it. */
export interface IndexedThread {
    id: string;
    seq: number;
    title: string;
}

/** An issue or PR a thread of the project touched (Thread.links). */
export interface RecordedLink {
    repo: string;
    number: number;
    kind: string;
    url: string;
}

/** What text can be resolved against. Built by buildIndex. */
export interface ReferenceIndex {
    threads: ReadonlyMap<number, IndexedThread>;
    /** The repository an unqualified "PR #N" is in, when there is one. */
    repo?: string;
    links: ReadonlyMap<number, readonly RecordedLink[]>;
    /** Issues and PRs the message itself links to by URL (withMentions); they come first. */
    mentioned?: ReadonlyMap<number, readonly RecordedLink[]>;
    /** The project whose library paths link (libraryPaths.ts), when there is one. */
    library?: string;
}

export type Ref =
    | { type: 'thread'; id: string; seq: number }
    | { type: 'github'; repo: string; number: number; url: string }
    | { type: 'file'; path: string };

/** Text as it reads: plain runs, and runs that refer to something. */
export type Segment = string | { text: string; ref: Ref };

export const emptyIndex: ReferenceIndex = { threads: new Map(), links: new Map() };

/**
 * The index of a project's threads. `repos` are the project's GitHub
 * repositories (owner/name); `focusRepo` is the one the message is about (an
 * open thread's), which wins. Without it, the default is the one repository
 * the project knows, counting the ones its threads recorded links in.
 */
export function buildIndex({ threads, repos = [], focusRepo, links = [], library }: {
    threads: readonly IndexedThread[];
    repos?: readonly string[];
    focusRepo?: string;
    links?: readonly RecordedLink[];
    library?: string;
}): ReferenceIndex {
    const bySeq = new Map<number, IndexedThread>();
    for (const t of threads) if (t.seq > 0) bySeq.set(t.seq, t);
    const byNumber = new Map<number, RecordedLink[]>();
    for (const l of links) {
        if (!REPO.test(l.repo)) continue;
        const list = byNumber.get(l.number) ?? [];
        if (!list.some((k) => sameRepo(k.repo, l.repo) && k.kind === l.kind)) list.push(l);
        byNumber.set(l.number, list);
    }
    const known = new Set([...repos, ...links.map((l) => l.repo)].filter((r) => REPO.test(r)).map((r) => r.toLowerCase()));
    const only = known.size === 1 ? [...repos, ...links.map((l) => l.repo)].find((r) => REPO.test(r)) : undefined;
    return { threads: bySeq, repo: focusRepo && REPO.test(focusRepo) ? focusRepo : only, links: byNumber, library };
}

const REPO = /^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\/[A-Za-z0-9._-]+$/;
const sameRepo = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

// A reference never starts right after one of these (inside a word, a path,
// an entity), nor ends right before an ASCII word character ("#12ab").
const WORD_BEFORE = /[A-Za-z0-9_&#/.\\-]/;
const KEYWORD_BEFORE = /[A-Za-z0-9_]/;
const WORD_AFTER = /[A-Za-z0-9_]/;

const PATTERN = new RegExp([
    // owner/repo#N
    String.raw`(?<owner>[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)/(?<name>[A-Za-z0-9._-]+)#(?<qn>\d{1,7})`,
    // PR #N, pull request #N, issue #N, thread #N
    String.raw`(?<kw>pull request|PR|issue|thread|线程) ?#(?<kn>\d{1,7})`,
    // #N
    String.raw`#(?<hn>\d{1,7})`,
].join('|'), 'giu');

const ID_PREFIX = /^[ \t]+([0-9a-f]{4,})(?![A-Za-z0-9_])/;

const githubUrl = (repo: string, number: number, kind?: string) =>
    `https://github.com/${repo}/${kind === 'pr' ? 'pull' : 'issues'}/${number}`;

/** The one link of the list with this number (of this kind, if given) by repository, or none. */
function only(list: readonly RecordedLink[] | undefined, kind?: string): RecordedLink | undefined {
    const of = (list ?? []).filter((l) => !kind || l.kind === kind);
    const repos = new Set(of.map((l) => l.repo.toLowerCase()));
    return repos.size === 1 ? of[0] : undefined;
}

/**
 * The item #N names, as far as it is known: the one the message links to, else
 * the one recorded in the repository in focus, else the one repository a
 * thread recorded #N in.
 */
function recorded(index: ReferenceIndex, number: number, kind?: string): RecordedLink | undefined {
    const mentioned = only(index.mentioned?.get(number), kind);
    if (mentioned) return mentioned;
    const list = index.links.get(number);
    const inFocus = index.repo && list?.find((l) => sameRepo(l.repo, index.repo!) && (!kind || l.kind === kind));
    return inFocus || only(list, kind);
}

/**
 * The index for one message: what it links to by URL (`hrefs`) names its
 * "PR #N" and "#N" first. "Opened PR #13: https://github.com/o/ssh/pull/13"
 * is that PR, whatever repository the conversation is about.
 */
export function withMentions(index: ReferenceIndex, hrefs: readonly string[]): ReferenceIndex {
    const mentioned = new Map<number, RecordedLink[]>();
    for (const href of hrefs) {
        const item = githubItem(href);
        if (!item) continue;
        const list = mentioned.get(item.number) ?? [];
        if (!list.some((l) => sameRepo(l.repo, item.repo) && l.kind === item.kind)) list.push({ ...item, url: href });
        mentioned.set(item.number, list);
    }
    return mentioned.size ? { ...index, mentioned } : index;
}

function github(index: ReferenceIndex, repo: string, number: number, kind?: string): Ref {
    const known = [...(index.mentioned?.get(number) ?? []), ...(index.links.get(number) ?? [])].find((l) => sameRepo(l.repo, repo) && (!kind || l.kind === kind));
    return { type: 'github', repo, number, url: known?.url.startsWith('https://') ? known.url : githubUrl(repo, number, kind) };
}

// How far "#N" reaches when its thread's title or id prefix follows it.
function threadTail(rest: string, thread: IndexedThread): number {
    const title = thread.title.trim();
    const spaces = /^[ \t]+/.exec(rest)?.[0].length ?? 0;
    if (spaces > 0 && title && rest.startsWith(title, spaces)) {
        const after = rest.charAt(spaces + title.length);
        if (!WORD_AFTER.test(after)) return spaces + title.length;
    }
    const id = ID_PREFIX.exec(rest);
    if (id && thread.id.startsWith(id[1])) return id[0].length;
    return -1;
}

/**
 * Splits text into plain runs and references. `before` is the character in
 * front of the text (a run of text inside a paragraph), for the boundary rule.
 */
export function linkify(text: string, index: ReferenceIndex, before = ''): Segment[] {
    // Library paths first: what is left of the text is read for the rest.
    if (index.library && text.includes('library/')) {
        const out: Segment[] = [];
        let prev = before;
        for (const part of splitLibraryPaths(text, index.library)) {
            if (typeof part === 'string') out.push(...linkify(part, { ...index, library: undefined }, prev));
            else out.push({ text: part.text, ref: { type: 'file', path: part.path } });
            prev = typeof part === 'string' ? part : part.text;
        }
        return out;
    }
    const out: Segment[] = [];
    let last = 0;
    const push = (from: number, to: number, ref: Ref) => {
        if (from > last) out.push(text.slice(last, from));
        out.push({ text: text.slice(from, to), ref });
        last = to;
    };
    PATTERN.lastIndex = 0;
    for (let m = PATTERN.exec(text); m; m = PATTERN.exec(text)) {
        const start = m.index;
        let end = start + m[0].length;
        const prev = start > 0 ? text.charAt(start - 1) : before.slice(-1);
        const g = m.groups ?? {};
        const ok = !WORD_AFTER.test(text.charAt(end)) && !(g.kw ? KEYWORD_BEFORE : WORD_BEFORE).test(prev);
        let ref: Ref | undefined;
        if (ok && g.qn) {
            ref = github(index, `${g.owner}/${g.name}`, Number(g.qn));
        } else if (ok && g.kn) {
            const n = Number(g.kn);
            const kw = g.kw.toLowerCase();
            if (kw === 'thread' || kw === '线程') {
                const t = index.threads.get(n);
                if (t) ref = { type: 'thread', id: t.id, seq: n };
            } else {
                const kind = kw === 'issue' ? 'issue' : 'pr';
                const repo = recorded(index, n, kind)?.repo ?? index.repo;
                if (repo) ref = github(index, repo, n, kind);
            }
        } else if (ok && g.hn) {
            const n = Number(g.hn);
            const link = recorded(index, n);
            const t = index.threads.get(n);
            const tail = t ? threadTail(text.slice(end), t) : -1;
            if (t && tail >= 0) {
                ref = { type: 'thread', id: t.id, seq: n };
                end += tail;
            } else if (link) {
                ref = github(index, link.repo, n, link.kind);
            }
        }
        if (ref) {
            push(start, end, ref);
            PATTERN.lastIndex = end;
        } else if (ok && !g.hn) {
            // A qualified reference that names nothing here stays text as a
            // whole: "thread #9" never falls back to a PR #9.
            PATTERN.lastIndex = end;
        } else {
            // Not a reference here; a shorter one may start inside it ("xPR #3").
            PATTERN.lastIndex = start + 1;
        }
    }
    if (last < text.length) out.push(text.slice(last));
    return out;
}

/** An issue or PR page on github.com, as a URL names it. */
export function githubItem(href: string): { repo: string; number: number; kind: 'pr' | 'issue' } | undefined {
    const m = /^https:\/\/(?:www\.)?github\.com\/([A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\/[A-Za-z0-9._-]+)\/(pull|issues)\/(\d{1,7})\/?(?:#[^\s]*)?$/i.exec(href);
    if (!m) return undefined;
    return { repo: m[1], number: Number(m[3]), kind: m[2].toLowerCase() === 'pull' ? 'pr' : 'issue' };
}

/**
 * How a bare GitHub issue or PR URL reads: "PR #12" / "issue #12" in the
 * repository the message is about, "owner/repo#12" elsewhere. Undefined for
 * any other URL, which shows as written.
 */
export function githubLabel(href: string, index: ReferenceIndex): string | undefined {
    const item = githubItem(href);
    if (!item) return undefined;
    if (index.repo && sameRepo(index.repo, item.repo)) return `${item.kind === 'pr' ? 'PR' : 'issue'} #${item.number}`;
    return `${item.repo}#${item.number}`;
}

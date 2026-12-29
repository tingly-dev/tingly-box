import { describe, expect, it } from 'vitest';
import { buildIndex, emptyIndex, githubItem, githubLabel, linkify, withMentions, type ReferenceIndex, type Segment } from './references';

// A reference shows as [text → target]: T13 for thread 13, owner/repo#N (and
// the kind, from the URL) for GitHub.
const show = (segments: Segment[]) => segments.map((s) => {
    if (typeof s === 'string') return s;
    if (s.ref.type === 'thread') return `[${s.text} → T${s.ref.seq}]`;
    if (s.ref.type === 'file') return `[${s.text} → file ${s.ref.path}]`;
    const kind = s.ref.url.includes('/pull/') ? 'pr' : 'issue';
    return `[${s.text} → ${s.ref.repo}#${s.ref.number} ${kind}]`;
}).join('');

const threads = [
    { id: 'a1b2c3d4-0000-4000-8000-000000000001', seq: 3, title: 'Fix login' },
    { id: 'f0e1d2c3-0000-4000-8000-000000000002', seq: 13, title: 'Linkify URLs, PRs and threads in chat' },
    { id: '99887766-0000-4000-8000-000000000003', seq: 7, title: '修复登录' },
];
const links = [
    { repo: 'acme/app', number: 2994, kind: 'pr', url: 'https://github.com/acme/app/pull/2994' },
    { repo: 'acme/app', number: 40, kind: 'issue', url: 'https://github.com/acme/app/issues/40' },
];
// One repository: the project's.
const one = buildIndex({ threads, repos: ['acme/app'], links });
// Two repositories and no thread in focus: only what is qualified or recorded.
const two = buildIndex({ threads, repos: ['acme/app', 'acme/docs'], links });
// The same project, read from a thread on acme/docs.
const focused = buildIndex({ threads, repos: ['acme/app', 'acme/docs'], focusRepo: 'acme/docs', links });

// A thread on tingly-box that opened tingly-ssh#13 too.
const cross = buildIndex({
    threads,
    repos: ['tingly-dev/tingly-box'],
    focusRepo: 'tingly-dev/tingly-box',
    links: [
        { repo: 'tingly-dev/tingly-box', number: 3439, kind: 'pr', url: 'https://github.com/tingly-dev/tingly-box/pull/3439' },
        { repo: 'tingly-dev/tingly-ssh', number: 13, kind: 'pr', url: 'https://github.com/tingly-dev/tingly-ssh/pull/13' },
    ],
});

type Case = [name: string, index: ReferenceIndex, text: string, want: string];
const cases: Case[] = [
    // owner/repo#N
    ['qualified', emptyIndex, 'see acme/app#12 now', 'see [acme/app#12 → acme/app#12 issue] now'],
    ['qualified, recorded PR keeps its URL', one, 'acme/app#2994', '[acme/app#2994 → acme/app#2994 pr]'],
    ['qualified with dots and dashes', emptyIndex, 'tingly-dev/tingly-box.js#3', '[tingly-dev/tingly-box.js#3 → tingly-dev/tingly-box.js#3 issue]'],
    ['qualified inside a path is not one', emptyIndex, 'src/acme/app#12', 'src/acme/app#12'],
    ['qualified glued to a word is not one', emptyIndex, 'x.acme/app#12', 'x.acme/app#12'],
    ['qualified followed by letters is not one', emptyIndex, 'acme/app#12ab', 'acme/app#12ab'],
    // PR / issue keywords
    ['PR #N in the one repository', one, 'merged PR #12.', 'merged [PR #12 → acme/app#12 pr].'],
    ['PR#N', one, 'PR#12', '[PR#12 → acme/app#12 pr]'],
    ['lower-case pr #N', one, 'pr #12', '[pr #12 → acme/app#12 pr]'],
    ['pull request #N', one, 'pull request #12 is open', '[pull request #12 → acme/app#12 pr] is open'],
    ['issue #N', one, 'closes issue #40', 'closes [issue #40 → acme/app#40 issue]'],
    ['PR #N without a repository', emptyIndex, 'PR #12', 'PR #12'],
    ['PR #N, two repositories, not recorded', two, 'PR #12', 'PR #12'],
    ['PR #N, two repositories, recorded once', two, 'PR #2994', '[PR #2994 → acme/app#2994 pr]'],
    ['PR #N in the thread\'s repository', focused, 'PR #12', '[PR #12 → acme/docs#12 pr]'],
    ['PR inside a word is not one', one, 'XPR #12', 'XPR #12'],
    ['PR #N followed by letters is not one', one, 'PR #12a', 'PR #12a'],
    ['two PRs', one, 'PR #1, PR #2', '[PR #1 → acme/app#1 pr], [PR #2 → acme/app#2 pr]'],
    // Threads
    ['thread #N', one, 'see thread #13', 'see [thread #13 → T13]'],
    ['Thread #N capitalised', one, 'Thread #3 is done', '[Thread #3 → T3] is done'],
    ['线程 #N', one, '线程 #3 完成了', '[线程 #3 → T3] 完成了'],
    ['线程#N', one, '线程#3完成了', '[线程#3 → T3]完成了'],
    ['thread #N that does not exist stays text', one, 'thread #99', 'thread #99'],
    ['thread #N never falls back to a PR', one, 'thread #2994', 'thread #2994'],
    ['#N with its title', one, '#13 Linkify URLs, PRs and threads in chat is ready', '[#13 Linkify URLs, PRs and threads in chat → T13] is ready'],
    ['#N with its title in IM brackets', one, '[#3 Fix login] done', '[[#3 Fix login → T3]] done'],
    ['#N with a CJK title', one, '#7 修复登录：完成', '[#7 修复登录 → T7]：完成'],
    ['#N with its id prefix (the coordinator\'s form)', one, 'started #3 a1b2c3d4.', 'started [#3 a1b2c3d4 → T3].'],
    ['#N with another thread\'s id prefix', one, '#3 f0e1d2c3', '#3 f0e1d2c3'],
    ['#N with a different title', one, '#3 Fix logout', '#3 Fix logout'],
    ['#N with the title as part of a longer word', one, '#3 Fix logins', '#3 Fix logins'],
    // Bare #N
    ['bare #N stays text even when the thread exists', one, 'see #13 now', 'see #13 now'],
    ['bare #N recorded on a thread is GitHub\'s', one, 'Fix crash (#2994)', 'Fix crash ([#2994 → acme/app#2994 pr])'],
    ['bare #N recorded as an issue', one, '#40', '[#40 → acme/app#40 issue]'],
    ['bare #N recorded in two repositories stays text', buildIndex({ threads: [], links: [...links, { repo: 'acme/docs', number: 2994, kind: 'pr', url: 'https://github.com/acme/docs/pull/2994' }] }), '#2994', '#2994'],
    ['bare #N, not recorded', one, '#12', '#12'],
    ['hex colour', one, 'color: #2994ff', 'color: #2994ff'],
    ['entity', one, '&#2994;', '&#2994;'],
    ['inside a word', one, 'abc#2994', 'abc#2994'],
    ['after a slash', one, 'path/#2994', 'path/#2994'],
    ['double hash', one, '##2994', '##2994'],
    // Punctuation and CJK around references
    ['CJK before and after', one, '见PR #12，然后合并', '见[PR #12 → acme/app#12 pr]，然后合并'],
    ['full-width parens', one, '（PR #12）', '（[PR #12 → acme/app#12 pr]）'],
    ['bare recorded #N in CJK text', one, '已合并#2994。', '已合并[#2994 → acme/app#2994 pr]。'],
    ['trailing punctuation', one, 'PR #12! PR #13? (PR #14)', '[PR #12 → acme/app#12 pr]! [PR #13 → acme/app#13 pr]? ([PR #14 → acme/app#14 pr])'],
    ['nothing to link', one, 'plain text', 'plain text'],
    // A thread on one repository that also opened a PR in another
    ['PR #N recorded only in another repository', cross, 'PR #13 is open', '[PR #13 → tingly-dev/tingly-ssh#13 pr] is open'],
    ['PR #N recorded in the repository in focus', cross, 'PR #3439', '[PR #3439 → tingly-dev/tingly-box#3439 pr]'],
    ['PR #N recorded nowhere is in the repository in focus', cross, 'PR #12', '[PR #12 → tingly-dev/tingly-box#12 pr]'],
    ['bare #N recorded in another repository', cross, '(#13)', '([#13 → tingly-dev/tingly-ssh#13 pr])'],
    // The message names the item by its URL: its "PR #N" is that one
    ['PR #N the message links to', withMentions(focused, ['https://github.com/acme/ssh/pull/12']), 'opened PR #12: https://github.com/acme/ssh/pull/12', 'opened [PR #12 → acme/ssh#12 pr]: https://github.com/acme/ssh/pull/12'],
    ['bare #N the message links to', withMentions(focused, ['https://github.com/acme/ssh/pull/12']), '**#12**', '**[#12 → acme/ssh#12 pr]**'],
    ['an issue URL is not a PR #N', withMentions(focused, ['https://github.com/acme/ssh/issues/12']), 'PR #12', '[PR #12 → acme/docs#12 pr]'],
];

describe('linkify', () => {
    it.each(cases)('%s', (_name, index, text, want) => {
        expect(show(linkify(text, index))).toBe(want);
    });

    it('reads the character before a run of text for the boundary', () => {
        // "abc**#2994**" is a run "#2994" after "c" in another token: not one.
        expect(show(linkify('#2994', one, 'c'))).toBe('#2994');
        expect(show(linkify('#2994', one, ' '))).toBe('[#2994 → acme/app#2994 pr]');
    });

    it('keeps the text whole', () => {
        const text = 'PR #12 and acme/app#3 and #13 Linkify URLs, PRs and threads in chat.';
        expect(linkify(text, one).map((s) => (typeof s === 'string' ? s : s.text)).join('')).toBe(text);
    });
});

describe('buildIndex', () => {
    it('takes the one repository the project knows, configured or recorded', () => {
        expect(buildIndex({ threads: [], repos: ['acme/app'] }).repo).toBe('acme/app');
        expect(buildIndex({ threads: [], links }).repo).toBe('acme/app');
        expect(buildIndex({ threads: [], repos: ['acme/app'], links: [{ ...links[0], repo: 'acme/docs' }] }).repo).toBeUndefined();
        expect(buildIndex({ threads: [], repos: ['acme/App', 'acme/app'] }).repo).toBe('acme/App');
        expect(buildIndex({ threads: [] }).repo).toBeUndefined();
    });

    it('prefers the repository in focus', () => {
        expect(buildIndex({ threads: [], repos: ['acme/app'], focusRepo: 'acme/docs' }).repo).toBe('acme/docs');
    });

    it('leaves out the coordinator (seq 0)', () => {
        expect(buildIndex({ threads: [{ id: 'x', seq: 0, title: 'Main' }] }).threads.size).toBe(0);
    });
});

describe('github URLs', () => {
    it.each([
        ['https://github.com/acme/app/pull/12', 'PR #12'],
        ['https://github.com/acme/app/pull/12/', 'PR #12'],
        ['https://github.com/acme/app/issues/40', 'issue #40'],
        ['https://github.com/acme/app/pull/12#issuecomment-1', 'PR #12'],
        ['https://github.com/acme/docs/pull/12', 'acme/docs#12'],
        ['https://www.github.com/acme/docs/issues/3', 'acme/docs#3'],
        ['https://github.com/acme/app/pull/12/files', undefined],
        ['https://github.com/acme/app', undefined],
        ['http://github.com/acme/app/pull/12', undefined],
        ['https://example.com/acme/app/pull/12', undefined],
    ])('%s reads %s', (href, label) => {
        expect(githubLabel(href, one)).toBe(label);
    });

    it('names the item', () => {
        expect(githubItem('https://github.com/acme/app/pull/12')).toEqual({ repo: 'acme/app', number: 12, kind: 'pr' });
    });
});

describe('library paths', () => {
    const index = buildIndex({ threads, library: 'p123' });
    it('links an absolute path into the project library and library/<path>', () => {
        expect(show(linkify('Saved to /home/u/.tingly-box/projects/p123/library/outputs/t1/report.md.', index)))
            .toBe('Saved to [/home/u/.tingly-box/projects/p123/library/outputs/t1/report.md → file outputs/t1/report.md].');
        expect(show(linkify('见 library/uploads/a.png，以及 thread #3 Fix login', index)))
            .toBe('见 [library/uploads/a.png → file uploads/a.png]，以及 [thread #3 → T3] Fix login');
    });
    it('leaves other projects and paths that only contain library/ alone', () => {
        expect(show(linkify('/x/projects/other/library/a.md and src/library/x.ts and mylibrary/x', index)))
            .toBe('/x/projects/other/library/a.md and src/library/x.ts and mylibrary/x');
    });
    it('links nothing without a library', () => {
        expect(show(linkify('library/a.md', buildIndex({ threads })))).toBe('library/a.md');
    });
});

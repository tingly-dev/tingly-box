import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import MarkdownView from './MarkdownView';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
afterEach(cleanup);

// The one engine's `safe` mode, on its own: the library preview
// (LibraryPreview.test) runs the same rules through the dialog.
const view = (text: string, safe = true) => render(<MarkdownView content={text} safe={safe} />).container;
const hrefs = (c: HTMLElement) => [...c.querySelectorAll('a')].map((a) => a.getAttribute('href'));

describe('safe links', () => {
    it.each([
        ['javascript:', '[x](javascript:alert(1))'],
        ['mixed-case javascript:', '[x](JaVaScRiPt:alert(1))'],
        ['entity-encoded javascript:', '[x](&#106;avascript:alert(1))'],
        ['whitespace-obfuscated javascript:', '[x](<java\tscript:alert(1)>)'],
        ['data:', '[x](data:text/html;base64,PHNjcmlwdD4=)'],
        ['vbscript:', '[x](vbscript:msgbox(1))'],
        ['file:', '[x](file:///etc/passwd)'],
        ['blob:', '[x](blob:https://x.test/1)'],
        ['ftp:', '[x](ftp://host/file)'],
        ['tel:', '[x](tel:123)'],
        ['relative path', '[x](../secret.md)'],
        ['protocol-relative', '[x](//evil.test/a)'],
        ['in-page anchor', '[x](#top)'],
        ['reference definition', '[x][1]\n\n[1]: javascript:alert(1)'],
        ['autolink', '<javascript:alert(1)>'],
        ['link in a table cell', '| a |\n| - |\n| [x](javascript:alert(1)) |'],
        ['link in a list', '- [x](data:text/html,hi)'],
    ])('drops the target of a %s link and keeps its text', (_name, md) => {
        const c = view(md);
        expect(c.querySelector('a, [href]')).toBeNull();
        expect(c.textContent).toMatch(/x|javascript/);
    });

    it('keeps http, https and mailto links, opening in a new tab without opener or referrer', () => {
        const c = view('[web](https://example.com/a?b=1) [plain](http://example.com) [mail](mailto:me@example.com) https://auto.example.com www.example.org');
        expect(hrefs(c)).toEqual(['https://example.com/a?b=1', 'http://example.com', 'mailto:me@example.com', 'https://auto.example.com', 'http://www.example.org']);
        for (const a of c.querySelectorAll('a')) {
            expect(a).toHaveAttribute('target', '_blank');
            expect(a).toHaveAttribute('rel', 'noopener noreferrer');
        }
    });

    it('drops the title of a kept link', () => {
        expect(view('[t](https://t.co "hover")').querySelector('a')).not.toHaveAttribute('title');
    });

    it('leaves a half-streamed link as text, and its finished form filtered', () => {
        expect(view('see [x](javascript:al').querySelector('a')).toBeNull();
        expect(view('see [x](javascript:alert(1))').querySelector('a')).toBeNull();
    });
});

describe('safe images', () => {
    it('never renders an image: the alt text stands in, the remote address is only a tooltip', () => {
        const c = view([
            '![remote pic](https://evil.test/track.png)',
            '![](https://evil.test/blank.png)',
            '![inline](data:image/png;base64,iVBORw0KGgo=)',
            '![local](other.png)',
            '![ref][r]',
            '',
            '[r]: http://evil.test/x.gif',
        ].join('\n\n'));
        expect(c.querySelector('img, picture, source, video, audio, object, embed')).toBeNull();
        const spans = [...c.querySelectorAll('p > span')];
        expect(spans.map((s) => [s.textContent, s.getAttribute('title')])).toEqual([
            ['remote pic', 'https://evil.test/track.png'],
            ['[image]', 'https://evil.test/blank.png'],
            ['inline', null],
            ['local', null],
            ['ref', 'http://evil.test/x.gif'],
        ]);
    });

    it('keeps a badge link a single link, with the badge as text', () => {
        const c = view('[![badge](https://evil.test/badge.svg)](https://example.com)');
        expect(c.querySelector('img')).toBeNull();
        expect(hrefs(c)).toEqual(['https://example.com']);
        expect(c.querySelector('a a')).toBeNull();
        expect(c.querySelector('a')).toHaveTextContent('badge');
    });
});

describe('raw HTML', () => {
    it.each([true, false])('is shown as text, never rendered (safe: %s)', (safe) => {
        const c = view([
            '<script>alert(1)</script>',
            '<img src="https://evil.test/p.gif" onerror="alert(2)">',
            '<iframe src="https://evil.test"></iframe>',
            '<a href="javascript:alert(3)" onclick="alert(4)">raw link</a>',
            '<svg onload="alert(5)"></svg>',
            '<style>body{display:none}</style>',
            '<form action="https://evil.test"><input name="x"></form>',
            'inline <b onclick="x()">bold</b> tag',
        ].join('\n\n'), safe);
        expect(c.querySelector('script, img, iframe, svg, style, form, input, b, [onclick], [onerror], [onload]')).toBeNull();
        expect(c.querySelector('a')).toBeNull();
        expect(c.textContent).toContain('<script>alert(1)</script>');
    });
});

describe('without safe', () => {
    it('renders images and keeps relative links', () => {
        const c = view('![pic](https://img.test/a.png) [rel](./a.md)', false);
        expect(c.querySelector('img')).toHaveAttribute('src', 'https://img.test/a.png');
        expect(hrefs(c)).toEqual(['./a.md']);
    });

    it('still never links javascript: or data:', () => {
        const c = view('[js](javascript:alert(1)) [data](data:text/html,hi)', false);
        expect(hrefs(c).filter(Boolean)).toEqual([]);
    });
});

it('keeps a table column\'s alignment', () => {
    const c = view('| a | b | c |\n| - | :-: | -: |\n| 1 | 2 | 3 |');
    expect([...c.querySelectorAll('td')].map((td) => getComputedStyle(td).textAlign)).toEqual(['start', 'center', 'right']);
});

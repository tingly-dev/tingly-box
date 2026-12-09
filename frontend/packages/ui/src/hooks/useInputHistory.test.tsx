import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { mergeHistory, useInputHistory, type HistoryItem } from './useInputHistory';

const NONE: string[] = [];

function Box({ entries = NONE, storageKey, enabled, initial = '', onSent }: {
    entries?: Array<string | HistoryItem>; storageKey?: string; enabled?: boolean; initial?: string; onSent?: () => void;
}) {
    const [value, setValue] = useState(initial);
    const history = useInputHistory({ value, onChange: setValue, entries, storageKey, enabled });
    return (
        <>
            <textarea
                aria-label="box"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                onKeyDown={(e) => {
                    if (history.onKeyDown(e)) return;
                    if (e.key === 'Enter') {
                        e.preventDefault();
                        history.record(value);
                        setValue('');
                        onSent?.();
                    }
                }}
            />
            <span data-testid="browsing">{String(history.browsing)}</span>
        </>
    );
}

const box = () => screen.getByLabelText('box') as HTMLTextAreaElement;
const key = (k: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(box(), { key: k, ...init });
const caret = (pos: number) => box().setSelectionRange(pos, pos);

afterEach(() => localStorage.clear());

describe('useInputHistory', () => {
    it('Up in an empty box recalls the newest entry, then older ones', () => {
        render(<Box entries={['third', 'second', 'first']} />);
        key('ArrowUp');
        expect(box().value).toBe('third');
        key('ArrowUp');
        expect(box().value).toBe('second');
        key('ArrowUp');
        key('ArrowUp');
        expect(box().value).toBe('first');
    });

    it('Down walks forward and past the newest entry restores the draft', () => {
        render(<Box entries={['b', 'a']} initial="my draft" />);
        caret(0);
        key('ArrowUp');
        expect(box().value).toBe('b');
        expect(screen.getByTestId('browsing').textContent).toBe('true');
        key('ArrowUp');
        expect(box().value).toBe('a');
        key('ArrowDown');
        expect(box().value).toBe('b');
        key('ArrowDown');
        expect(box().value).toBe('my draft');
        expect(screen.getByTestId('browsing').textContent).toBe('false');
    });

    it('Down with nothing recalled leaves the key to the textarea', () => {
        render(<Box entries={['a']} initial="text" />);
        const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true });
        box().dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
        expect(box().value).toBe('text');
    });

    it('in multi-line text, Up only recalls with the caret on the first line', () => {
        render(<Box entries={['old']} initial={'line one\nline two'} />);
        caret(12); // on the second line
        const ev = new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true, cancelable: true });
        box().dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
        expect(box().value).toBe('line one\nline two');
        caret(3); // first line
        key('ArrowUp');
        expect(box().value).toBe('old');
    });

    it('a recalled multi-line entry: Up puts the caret at its start, Down only moves on from its last line', () => {
        render(<Box entries={['newest', 'a\nb', 'oldest']} />);
        key('ArrowUp');
        key('ArrowUp');
        expect(box().value).toBe('a\nb');
        expect(box().selectionStart).toBe(0);
        // Up again from the first line keeps going.
        key('ArrowUp');
        expect(box().value).toBe('oldest');
        key('ArrowDown');
        expect(box().value).toBe('a\nb');
        expect(box().selectionStart).toBe(3); // end, on the last line
        caret(0); // first line: Down moves the caret, not the history
        const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true });
        box().dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
        expect(box().value).toBe('a\nb');
    });

    it('ignores a selection and modified keys', () => {
        render(<Box entries={['old']} initial="abc" />);
        box().setSelectionRange(0, 2);
        key('ArrowUp');
        expect(box().value).toBe('abc');
        caret(0);
        key('ArrowUp', { shiftKey: true });
        key('ArrowUp', { altKey: true });
        key('ArrowUp', { metaKey: true });
        key('ArrowUp', { ctrlKey: true });
        expect(box().value).toBe('abc');
    });

    it('does nothing while an IME composes', () => {
        render(<Box entries={['old']} />);
        key('ArrowUp', { isComposing: true });
        expect(box().value).toBe('');
        key('ArrowUp', { keyCode: 229 });
        expect(box().value).toBe('');
    });

    it('leaves the keys alone while disabled (a menu is open)', () => {
        render(<Box entries={['old']} enabled={false} />);
        key('ArrowUp');
        expect(box().value).toBe('');
    });

    it('editing a recalled entry ends browsing; the edit becomes the draft', () => {
        render(<Box entries={['b', 'a']} />);
        key('ArrowUp');
        fireEvent.change(box(), { target: { value: 'b edited' } });
        expect(screen.getByTestId('browsing').textContent).toBe('false');
        caret(0);
        key('ArrowUp');
        expect(box().value).toBe('b');
        key('ArrowDown');
        expect(box().value).toBe('b edited');
    });

    it('records what was sent, newest first and once, and keeps it across a remount', () => {
        const view = render(<Box storageKey="t.history" />);
        for (const s of ['one', 'two', 'one']) {
            fireEvent.change(box(), { target: { value: s } });
            key('Enter');
        }
        key('ArrowUp');
        expect(box().value).toBe('one');
        key('ArrowUp');
        expect(box().value).toBe('two');
        key('ArrowUp');
        expect(box().value).toBe('two');
        view.unmount();
        render(<Box storageKey="t.history" />);
        key('ArrowUp');
        expect(box().value).toBe('one');
    });
});

describe('mergeHistory', () => {
    it('orders by time, newest first, drops duplicates and blanks, and caps the list', () => {
        const merged = mergeHistory(
            [{ text: 'b', at: 20 }, { text: 'a', at: 10 }, { text: '  ', at: 30 }],
            [{ text: 'c', at: 25 }, { text: 'a ', at: 15 }],
            10,
        );
        expect(merged).toEqual(['c', 'b', 'a']);
        expect(mergeHistory(['x', 'y', 'z'], [], 2)).toEqual(['x', 'y']);
    });

    it('keeps entries without a time after the timed ones, in their order', () => {
        expect(mergeHistory(['old1', 'old2'], [{ text: 'new', at: 5 }], 10)).toEqual(['new', 'old1', 'old2']);
    });
});

describe('useInputHistory with soft-wrapped text', () => {
    // A fake layout: every 10 characters wrap onto a new 20px row. The
    // mirror's marker span is measured after the text in front of it.
    const ROW = 20;
    let restore: () => void;
    beforeEach(() => {
        const desc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'offsetTop')!;
        Object.defineProperty(HTMLElement.prototype, 'offsetTop', {
            configurable: true,
            get(this: HTMLElement) {
                if (this.tagName !== 'SPAN' || !this.parentElement) return 0;
                const before = this.previousSibling?.textContent ?? '';
                const rows = before.split('\n');
                const wrapped = rows.reduce((n, line, i) => n + (i === rows.length - 1 ? Math.floor(line.length / 10) : Math.floor(line.length / 10) + 1), 0);
                return wrapped * ROW;
            },
        });
        restore = () => Object.defineProperty(HTMLElement.prototype, 'offsetTop', desc);
    });
    afterEach(() => restore());

    const long = 'x'.repeat(25); // three rows: 0-9, 10-19, 20-24

    it('Up on a lower wrapped row moves the caret, from the top row it recalls', () => {
        render(<Box entries={['old']} initial={long} />);
        caret(15);
        const ev = new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true, cancelable: true });
        box().dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
        expect(box().value).toBe(long);
        caret(5);
        key('ArrowUp');
        expect(box().value).toBe('old');
    });

    it('Down above the last wrapped row moves the caret, from the last row it walks forward', () => {
        render(<Box entries={[long, 'older']} />);
        key('ArrowUp');
        key('ArrowUp');
        key('ArrowDown');
        expect(box().value).toBe(long);
        caret(12);
        const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true });
        box().dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
        expect(box().value).toBe(long);
        caret(22);
        key('ArrowDown');
        expect(box().value).toBe('');
    });

    it('a recalled entry that wraps gets the caret at its start on Up, so Up keeps going', () => {
        render(<Box entries={['short', long, 'oldest']} />);
        key('ArrowUp');
        expect(box().selectionStart).toBe(5); // one row: at its end
        key('ArrowUp');
        expect(box().value).toBe(long);
        expect(box().selectionStart).toBe(0);
        key('ArrowUp');
        expect(box().value).toBe('oldest');
    });
});

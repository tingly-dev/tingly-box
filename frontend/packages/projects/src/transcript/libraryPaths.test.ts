import { describe, expect, it } from 'vitest';
import { libraryPathOf, splitLibraryPaths } from './libraryPaths';

describe('libraryPathOf', () => {
    it('reads a whole code span or link target as a library path', () => {
        expect(libraryPathOf('/root/p1/library/outputs/a b.md', 'p1')).toBeNull();
        expect(libraryPathOf('/root/p1/library/outputs/a.md', 'p1')).toBe('outputs/a.md');
        expect(libraryPathOf('~/.tingly-box/projects/p1/library/uploads/x.png', 'p1')).toBe('uploads/x.png');
        expect(libraryPathOf('library/outputs/run/', 'p1')).toBe('outputs/run');
        expect(libraryPathOf('library/src/main.go:12:3', 'p1')).toBe('src/main.go');
        expect(libraryPathOf('/r/p1/library/notes.md#results', 'p1')).toBe('notes.md');
        expect(libraryPathOf('library/c.png?v=2', 'p1')).toBe('c.png');
        expect(libraryPathOf('file:///root/p1/library/%E6%8A%A5%E5%91%8A.md', 'p1')).toBe('报告.md');
    });
    it('refuses text that is more than a path, or another project', () => {
        expect(libraryPathOf('cat library/a.md', 'p1')).toBeNull();
        expect(libraryPathOf('/root/p2/library/a.md', 'p1')).toBeNull();
        expect(libraryPathOf('library/', 'p1')).toBeNull();
    });
});

describe('splitLibraryPaths', () => {
    it('keeps sentence punctuation outside the path', () => {
        expect(splitLibraryPaths('see library/a.md, then (library/b.txt).', 'p1')).toEqual([
            'see ', { text: 'library/a.md', path: 'a.md' }, ', then (', { text: 'library/b.txt', path: 'b.txt' }, ').',
        ]);
    });
});

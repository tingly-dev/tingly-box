import { describe, expect, it } from 'vitest';
import { joinPath, parentPath, pathBelow, separatorOf } from './paths';

describe('separatorOf', () => {
    it('reads a Unix path and a Windows path', () => {
        expect(separatorOf('/home/me/code')).toBe('/');
        expect(separatorOf('C:\\Users\\me')).toBe('\\');
    });
    it('keeps the Unix separator in a name that contains a backslash', () => {
        expect(separatorOf('/home/me/a\\b')).toBe('/');
    });
});

describe('joinPath', () => {
    it('joins without doubling a trailing separator', () => {
        expect(joinPath('/home/me', 'code')).toBe('/home/me/code');
        expect(joinPath('/home/me/', 'code')).toBe('/home/me/code');
        expect(joinPath('C:\\Users\\me', 'code')).toBe('C:\\Users\\me\\code');
    });
    it('joins at a root', () => {
        expect(joinPath('/', 'home')).toBe('/home');
        expect(joinPath('C:\\', 'Users')).toBe('C:\\Users');
    });
    it('keeps a backslash in a Unix name', () => {
        expect(joinPath('/home/me', 'a\\b')).toBe('/home/me/a\\b');
    });
});

describe('pathBelow', () => {
    it('returns the part below a root, and empty for the root itself', () => {
        expect(pathBelow('/home/me/code/api', '/home/me')).toBe('code/api');
        expect(pathBelow('/home/me', '/home/me')).toBe('');
        expect(pathBelow('/home/me/', '/home/me')).toBe('');
    });
    it('refuses a sibling and a name-prefix sibling', () => {
        expect(pathBelow('/home/other/code', '/home/me')).toBeNull();
        expect(pathBelow('/a/project-other', '/a/project')).toBeNull();
    });
    it('matches a Windows drive path without case', () => {
        expect(pathBelow('C:\\Users\\Me\\code', 'c:\\users\\me')).toBe('code');
        expect(pathBelow('C:\\Users\\me', 'C:\\Users\\me')).toBe('');
    });
    it('does not split a backslash name on Unix', () => {
        expect(pathBelow('/home/me/a\\b', '/home/me')).toBe('a\\b');
    });
});

describe('parentPath', () => {
    it('walks up without a trailing separator', () => {
        expect(parentPath('/home/me/code')).toBe('/home/me');
        expect(parentPath('/home/me/code/')).toBe('/home/me');
        expect(parentPath('C:\\Users\\me\\code')).toBe('C:\\Users\\me');
    });
    it('stops at a filesystem root', () => {
        expect(parentPath('/home')).toBe('/');
        expect(parentPath('/')).toBeNull();
        expect(parentPath('C:\\')).toBeNull();
        expect(parentPath('C:\\Users')).toBe('C:\\');
    });
    it('has no parent for a bare name', () => {
        expect(parentPath('code')).toBeNull();
    });
});

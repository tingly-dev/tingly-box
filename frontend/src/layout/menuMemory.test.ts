import { afterEach, expect, it, vi } from 'vitest';
import { menuMemory } from './menuMemory';

afterEach(() => {
    vi.restoreAllMocks();
    sessionStorage.clear();
    localStorage.clear();
});

it('keeps menu clicks local to the tab until navigation resolves', () => {
    menuMemory.saveActivity('dashboard');
    menuMemory.selectActivity('scenario');
    menuMemory.selectSection('team');
    expect(menuMemory.activity()).toBe('scenario');
    expect(menuMemory.section()).toBe('team');
    sessionStorage.clear();
    expect(menuMemory.activity()).toBe('dashboard');
    expect(menuMemory.section()).toBeNull();
});

it('uses the local fallback when session storage is unavailable', () => {
    vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => { throw new Error('blocked'); });
    menuMemory.saveActivity('projects');
    expect(menuMemory.activity()).toBe('projects');
    expect(menuMemory.section()).toBeNull();
});

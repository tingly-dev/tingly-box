import { describe, expect, it } from 'vitest';
import { buildLaunchCommand, commandModeForSource } from './useLaunchCommand';

describe('buildLaunchCommand', () => {
    it('launches the main settings with profile default, a profile by name', () => {
        expect(buildLaunchCommand('default', 'global')).toBe('tingly-box profile default');
        expect(buildLaunchCommand('work', 'global')).toBe('tingly-box profile work');
    });

    it('pins the running version under npx', () => {
        expect(buildLaunchCommand('default', 'npx', '1.2.3')).toBe('npx -y tingly-box@1.2.3 profile default');
        expect(buildLaunchCommand('default', 'npx')).toBe('npx -y tingly-box profile default');
    });
});

describe('commandModeForSource', () => {
    it('follows how this instance was launched', () => {
        expect(commandModeForSource('npx')).toBe('npx');
        expect(commandModeForSource('npm')).toBe('global');
        expect(commandModeForSource('binary')).toBe('global');
        expect(commandModeForSource(null)).toBeNull();
    });
});

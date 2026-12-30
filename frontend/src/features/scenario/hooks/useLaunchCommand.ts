import { useState } from 'react';
import { useVersion } from '@/contexts/VersionContext';

export type LaunchCommandMode = 'npx' | 'global';

// Maps a backend launch_source to the matching command mode, so the command
// opens on the form that already works for this install instead of always
// assuming npx. null means "no match" (not loaded yet): the mode stays.
export const commandModeForSource = (source: string | null): LaunchCommandMode | null => {
    switch (source) {
        case 'npx':
            return 'npx';
        case 'npm':
        case 'binary':
            return 'global';
        default:
            return null;
    }
};

// buildLaunchCommand is the terminal command that starts Claude Code through
// tingly-box: `tingly-box profile <ref>`, where ref is a profile's name or id,
// or "default" for the main settings.
export const buildLaunchCommand = (ref: string, mode: LaunchCommandMode, appVersion = ''): string => {
    if (mode === 'npx') {
        const packageSpec = appVersion ? `tingly-box@${appVersion}` : 'tingly-box';
        return `npx -y ${packageSpec} profile ${ref}`;
    }
    return `tingly-box profile ${ref}`;
};

/**
 * The launch command's npx / global mode and the app version it pins. npx
 * matches the primary installation path and does not assume the package also
 * put an executable on PATH; once the launch source arrives its matching mode
 * is shown, until the user picks one (a later poll never yanks the toggle out
 * from under them).
 */
export const useLaunchCommand = () => {
    // The version context already read the running version at startup; the
    // command pins that value, so there is nothing to fetch here.
    const { launchSource, currentVersion } = useVersion();
    const [chosen, setChosen] = useState<LaunchCommandMode | null>(null);

    const appVersion = currentVersion === 'Unknown' ? '' : currentVersion;
    const mode = chosen ?? commandModeForSource(launchSource) ?? 'npx';
    const build = (ref: string) => buildLaunchCommand(ref, mode, appVersion);
    return { mode, setMode: setChosen, build };
};

// The power-up registry: one row per `_global` on/off flag, rendered by both
// the gear's Power-ups menu (layout/PowerUpsMenu.tsx) and System →
// Experimental (features/system/GlobalExperimentalFeatures.tsx). A flag is added
// here once and shows in both, with the same name, icon and stage.
// Page-free on purpose (frontend/CLAUDE.md): the layout imports it.
// How to add one: .design/power-ups.md.
import type { SvgIconProps } from '@mui/material';
import type { ComponentType } from 'react';
import {
    Bolt as IconBolt,
    Computer as IconComputer,
    Users as IconUsers,
    Folder as IconFolder,
    Palette,
    Server as IconServer,
    Shield as IconShield,
} from '@/components/icons';
import { armProjectsImHint } from '@tingly/projects/im-hint';
import type { PowerUpFlag } from '@/constants/powerUpFlags';

export interface PowerUpDef {
    key: PowerUpFlag;
    icon: ComponentType<SvgIconProps>;
    /** i18n key, or `name` for a product name that is not translated. */
    nameKey?: string;
    name?: string;
    descriptionKey: string;
    /** Where an enabled row opens (the gear). */
    path: string;
    /** Maturity tag: 'exp' = experimental, 'beta' = usable but evolving. Absent = stable. */
    stage?: 'exp' | 'beta';
    /** Shown while the flag is on. 'warning' = it widens who can do what on
     *  this machine, shown in the gear too; 'info' only on the Experimental page. */
    enabledNotice?: { key: string; severity: 'warning' | 'info' };
    /** Its pages close when it is turned off: the gear leaves them and says so. */
    leavesPageWhenOff?: boolean;
    /** Runs once the server accepted turning it on, from either place. */
    onEnabled?: () => void;
}

export const POWER_UPS: readonly PowerUpDef[] = [
    {
        key: 'projects',
        icon: IconFolder,
        nameKey: 'layout.workspace',
        descriptionKey: 'system.experimentalFeatures.enableProjects',
        path: '/workspace',
        stage: 'beta',
        enabledNotice: { key: 'system.experimentalFeatures.projectsEnabledInfo', severity: 'warning' },
        leavesPageWhenOff: true,
        // First enablement of Projects: its home's IM hint pops once, there.
        onEnabled: armProjectsImHint,
    },
    {
        // Remote hosts live in the Projects sidebar, so the row opens Projects (/workspace).
        key: 'remote_hosts',
        icon: IconComputer,
        nameKey: 'system.experimentalFeatures.remoteHosts',
        descriptionKey: 'system.experimentalFeatures.enableRemoteHosts',
        path: '/workspace',
        stage: 'exp',
    },
    {
        // A remote host's Teams in the Team section (.design/team-remote-hosts.md G9);
        // its own switch, apart from the Projects side above.
        key: 'team_remote_hosts',
        icon: IconUsers,
        nameKey: 'system.experimentalFeatures.teamRemoteHosts',
        descriptionKey: 'system.experimentalFeatures.enableTeamRemoteHosts',
        path: '/agent/team',
        stage: 'exp',
    },
    {
        key: 'design',
        icon: Palette,
        name: 'Tingly-Design',
        descriptionKey: 'designWorkspace.description',
        path: '/design',
        leavesPageWhenOff: true,
    },
    {
        // Local models served in-process (.design/infer-extension.md §0): on,
        // it adds the builtin tingly-infer-* providers to Model Select, so its
        // row opens the gateway, where models are picked.
        key: 'infer',
        icon: IconServer,
        name: 'Infer',
        descriptionKey: 'system.experimentalFeatures.enableInfer',
        path: '/agent',
        stage: 'exp',
    },
    {
        key: 'guardrails',
        icon: IconShield,
        nameKey: 'system.experimentalFeatures.guardrails',
        descriptionKey: 'system.experimentalFeatures.enableGuardrails',
        path: '/guardrails',
        stage: 'exp',
        enabledNotice: { key: 'system.experimentalFeatures.guardrailsEnabledInfo', severity: 'info' },
    },
    {
        key: 'skill_ide',
        icon: IconBolt,
        nameKey: 'system.experimentalFeatures.skills',
        descriptionKey: 'system.experimentalFeatures.enableIdeSkills',
        path: '/prompt/skill',
        stage: 'exp',
    },
];

export const powerUpName = (p: PowerUpDef, t: (key: string) => string): string =>
    p.name ?? t(p.nameKey!);

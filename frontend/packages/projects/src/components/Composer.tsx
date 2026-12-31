import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Composer as CoreComposer, type ComposerProps as CoreProps, type SlashCommand } from '@tingly/composer';
import type { Attachment } from '../client';
import { BookmarkButton } from './MessageBookmarks';
import { ModelPicker } from './ModelPicker';
import { EffortPicker } from './EffortPicker';
import type { ModelSource } from '../hooks/useModels';
import { MAX_UPLOAD_BYTES } from '../utils/uploadLimit';

export type { BtwAnswer, SendMode } from '@tingly/composer';

/** A skill or config-defined command, as GET /projects/threads/{id}/commands lists it. */
export interface ProjectCommand {
    name: string;
    description: string;
    arguments?: boolean;
    prompt?: string;
    source?: string;
    /** Where a loaded skill lives: project, repo, user (home) or global (config.json). */
    scope?: string;
}

export interface ComposerProps extends Omit<CoreProps<Attachment>, 'commands' | 'manageCommands' | 'toolbarEnd' | 'btwAction' | 'maxUploadBytes'> {
    /** Shows the model picker when onModelChange is set. */
    model?: string;
    onModelChange?: (m: string) => void;
    /** What `model` is for, when other model pickers share the box. */
    modelLabel?: string;
    /** Shows the effort picker beside the model picker when onEffortChange is set. */
    effort?: string;
    onEffortChange?: (effort: string) => void;
    /** What `effort` is for, when other effort pickers share the box. */
    effortLabel?: string;
    /** Projects use their host's models; standalone Chats use their saved connection. */
    modelSource?: ModelSource;
    /**
     * Skills to offer beside the built-ins, from GET /projects/threads/{id}/commands.
     * They come from the project's .agents/skills (Agent Skills), with Claude
     * Code's files and config.json as read-compatible fallbacks. Selecting one
     * inserts "/name "; the host expands it to its instructions.
     */
    commands?: ProjectCommand[];
    /**
     * Opens the project's skill editor from the + menu's bottom area.
     * Without it the menu lists the skills but offers no editing.
     */
    onManageCommands?: () => void;
}

/** Home and config.json skills are "global"; everything nearer is "project". */
const isGlobalScope = (scope?: string): boolean => scope === 'user' || scope === 'global';

/**
 * The message box every Projects surface writes in: @tingly/composer with
 * what is Projects' own — the built-in commands Projects runs (/compact,
 * /btw, /clear) and the project's skills, the model and effort pickers, the
 * bookmark on a side answer, and the server's upload limit.
 */
export function Composer({ model, onModelChange, modelLabel, effort, onEffortChange, effortLabel, modelSource, commands, onManageCommands, ...rest }: ComposerProps) {
    const { t } = useTranslation('projects');
    // Built-ins first, then the loaded commands by name.
    const all = useMemo<SlashCommand[]>(() => [
        { name: 'compact', hint: t('composer.compactHint'), description: t('composer.compactDescription') },
        { name: 'btw', description: t('composer.btwDescription') },
        { name: 'clear', description: t('composer.clearDescription') },
        ...(commands ?? [])
            .slice()
            .sort((a, b) => a.name.localeCompare(b.name))
            .map((c) => ({
                name: c.name,
                hint: c.arguments ? t('composer.commandsArgsHint') : undefined,
                description: c.description,
                prompt: c.prompt,
                kind: t('composer.tag.skill'),
                source: t(isGlobalScope(c.scope) ? 'composer.tag.from.global' : 'composer.tag.from.project'),
                sourceTip: t(isGlobalScope(c.scope) ? 'composer.tag.tip.global' : 'composer.tag.tip.project'),
            })),
    ], [commands, t]);
    const pickers = (onModelChange || onEffortChange) && (
        <>
            {onModelChange && <ModelPicker value={model ?? ''} onChange={onModelChange} label={modelLabel} source={modelSource} disabled={rest.disabled} />}
            {onEffortChange && <EffortPicker value={effort ?? ''} onChange={onEffortChange} label={effortLabel} disabled={rest.disabled} />}
        </>
    );
    return (
        <CoreComposer<Attachment>
            {...rest}
            commands={all}
            manageCommands={onManageCommands && { label: t('project.commands.manage'), onClick: onManageCommands }}
            toolbarEnd={pickers || undefined}
            btwAction={(id) => <BookmarkButton target={id} />}
            maxUploadBytes={MAX_UPLOAD_BYTES}
        />
    );
}

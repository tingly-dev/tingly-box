import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, IconButton, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import { ArrowForward, FolderOpen, Stack } from '../icons';
import { useTranslation } from 'react-i18next';
import type { Attachment, components } from '../../client';
import { Composer } from '../Composer';
import { historyStorageKey } from '../../utils/storage';
import { FolderPicker, targetProjectId, type TargetProject } from './FolderPicker';
import { ThreadSettingsPickers } from '../ThreadSettingsPickers';
import { EffortPicker } from '../EffortPicker';
import { radius } from '@tingly/ui/theme/radius';
import { NAV_ROW_COMPACT_SX } from '@tingly/ui/theme/nav';
import type { SessionLaunch } from '../../host/ProjectsHost';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { fontWeights } from '@tingly/ui/theme/text';

interface Props {
    /** The folder the page is scoped to; the last used one when empty. */
    initialFolder?: string;
    /** The known folders' paths. */
    folders: string[];
    permissionModes: string[];
    onCreate: (folder: string, prompt: string, permissionMode: string, launch: SessionLaunch, attachments: Attachment[], effort: components['schemas']['EffortRequest']['effort']) => Promise<boolean>;
    onAddFolder?: () => void;
    /** Stores files for the first message of a session in `folder`. */
    onAttach: (folder: string, files: File[]) => Promise<Attachment[]>;
    /** Above the prompt: the Workdirs guide, when it shows. */
    guide?: ReactNode;
    /** Each new `seq` focuses the prompt, puts `text` in it when given (a suggestion: never sent on its own) and picks `folder` when given (one just added). */
    fill?: { seq: number; text?: string; folder?: string };
    /** Projects the text can go to instead of a folder (`FolderPicker`'s projects); `onSendToProject` sends it to the project's coordinator. */
    projects?: TargetProject[];
    onSendToProject?: (projectId: string, text: string) => Promise<boolean>;
    /**
     * With `projects` given, a Project | Workdir switch shows above the box and the picker lists one kind. `defaultProject`
     * is the picker value (`projectTarget`) the Project side opens on the first time; `onNewProject` runs when there is none.
     */
    defaultProject?: string;
    onNewProject?: () => void;
    /** An arrow at the strip's right end opens the picked project's page, without sending anything. */
    onOpenProject?: (projectId: string) => void;
}

/**
 * Opens straight onto the prompt: the folder is the first picker under the
 * text, so starting a task is type and Enter. The sidebar lists the folders,
 * so there is no second list of them here.
 */
export function NewSessionView({ initialFolder, folders, permissionModes, onCreate, onAddFolder, onAttach, guide, fill, projects, onSendToProject, defaultProject, onNewProject, onOpenProject }: Props) {
    const { t } = useTranslation('projects');
    const creatingRef = useRef(false);
    const [creating, setCreating] = useState(false);
    const [launch, setLaunch] = useState<SessionLaunch>({ profile: '', model: '' });
    const [picked, setPicked] = useState<string | null>(null);
    const [mode, setMode] = useState('');
    const [effort, setEffort] = useState<components['schemas']['EffortRequest']['effort']>('');
    const [text, setText] = useState('');
    const [hasAttachments, setHasAttachments] = useState(false);
    const [attachmentFolder, setAttachmentFolder] = useState<string | null>(null);
    const folder = attachmentFolder ?? picked ?? initialFolder ?? folders[0] ?? '';
    // A project picked as the target: its coordinator gets the text, on the project's own settings, without files.
    const projectId = targetProjectId(folder);
    const project = projectId ? projects?.find((p) => p.id === projectId) : undefined;
    // The mode follows the target; each side remembers the target it was last on, for switching back.
    const switchable = projects !== undefined;
    const busy = creating || hasAttachments;
    const lastOf = useRef<{ project?: string; folder?: string }>({});
    if (folder) lastOf.current[projectId ? 'project' : 'folder'] = folder;
    const switchTo = (next: 'project' | 'folder') => {
        if (next === 'project') {
            const target = lastOf.current.project ?? defaultProject;
            if (target) setPicked(target);
            else onNewProject?.();
        } else {
            const target = lastOf.current.folder ?? folders[0];
            if (target) setPicked(target);
            else onAddFolder?.();
        }
    };
    const box = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!fill) return;
        if (fill.text !== undefined) setText(fill.text);
        if (fill.folder) setPicked(fill.folder);
        box.current?.querySelector('textarea')?.focus();
        // Only a new request fills or focuses.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [fill?.seq]);
    const attachmentsChanged = useCallback((has: boolean) => {
        setHasAttachments(has);
        if (!has) setAttachmentFolder(null);
    }, []);

    return (
        <Box ref={box} sx={{ height: '100%', overflowY: 'auto', display: 'flex', flexDirection: 'column', px: 2 }}>
            <Box sx={{ width: '100%', maxWidth: 720, mx: 'auto', my: 'auto', py: { xs: 2, md: 5 }, flexShrink: 0 }}>
                {guide && <Box sx={{ mb: 4 }}>{guide}</Box>}
                <Typography variant="h5" sx={{ textAlign: 'center', mb: 3, fontWeight: fontWeights.medium }}>{t(project ? 'session.projectHeading' : 'session.heading')}</Typography>
                {switchable && (
                    <Box sx={{ mb: 1, display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 0.5 }}>
                        <ToggleButtonGroup exclusive size="small" sx={{ display: 'grid', gridTemplateColumns: '1fr 1fr', width: 'min(100%, 320px)' }} value={projectId ? 'project' : 'folder'} aria-label={t('session.modeLabel')}
                            onChange={(_, v: 'project' | 'folder' | null) => v && !busy && switchTo(v)}>
                            <Tooltip title={t('session.modeProjectTip')} enterDelay={400} arrow>
                                <ToggleButton value="project" aria-disabled={busy} sx={{ px: 2, textTransform: 'none', justifyContent: 'center', ...(busy && { color: 'text.disabled', '&.Mui-selected': { color: 'text.disabled' } }) }}><Stack fontSize="small" sx={{ mr: 0.75 }} />{t('session.modeProject')}</ToggleButton>
                            </Tooltip>
                            <Tooltip title={t('session.modeWorkdirTip')} enterDelay={400} arrow>
                                <ToggleButton value="folder" aria-disabled={busy} sx={{ px: 2, textTransform: 'none', justifyContent: 'center', ...(busy && { color: 'text.disabled', '&.Mui-selected': { color: 'text.disabled' } }) }}><FolderOpen fontSize="small" sx={{ mr: 0.75 }} />{t('session.modeWorkdir')}</ToggleButton>
                            </Tooltip>
                        </ToggleButtonGroup>
                        <Typography variant="caption" color="text.secondary" sx={{ maxWidth: 440, textAlign: 'center' }}>{t(projectId ? 'session.modeProjectHint' : 'session.modeWorkdirHint')}</Typography>
                    </Box>
                )}
                {/* The strip is a sidebar row's size and shape (32px, row radius), the name 14/500 like a tree item's. */}
                <Box sx={{ mb: 0.75, px: 0.5, minWidth: 0, minHeight: NAV_ROW_COMPACT_SX.minHeight, borderRadius: radius.row, bgcolor: 'action.hover', display: 'flex', alignItems: 'center' }}>
                    <FolderPicker value={folder} onChange={setPicked} folders={folders} onAddFolder={onAddFolder} onNewProject={onNewProject} disabled={creating || hasAttachments} projects={projects}
                        kind={switchable ? (projectId ? 'project' : 'folder') : undefined} />
                    {project && onOpenProject && (
                        <Tooltip title={t('session.openProject')}>
                            <IconButton size="small" aria-label={t('session.openProject')} onClick={() => onOpenProject(project.id)} sx={{ ml: 'auto', color: 'text.secondary', '&:hover': { color: 'text.primary' } }}>
                                <ArrowForward sx={{ fontSize: iconSize.sm }} />
                            </IconButton>
                        </Tooltip>
                    )}
                </Box>
                {hasAttachments && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.75 }}>{t('session.folderLockedByAttachments')}</Typography>}
                <Composer
                    autoFocus
                    keepUntilSent
                    keysHint
                    compactToolbar
                    historyKey={historyStorageKey('newSession')}
                    minRows={3}
                    placeholder={project ? t('session.projectPlaceholder', { name: project.name }) : t('session.promptPlaceholder')}
                    canSubmit={folder.trim() !== '' && !creating}
                    text={text}
                    onTextChange={setText}
                    onAccepted={(sent) => setText((prev) => (prev === sent ? '' : prev))}
                    onAttachmentsChange={attachmentsChanged}
                    attach={(files) => {
                        setAttachmentFolder(folder);
                        return onAttach(folder.trim(), files);
                    }}
                    // Files are stored under the folder's project, so there must be a folder first.
                    attachBlocked={project ? t('session.attachNotForProject') : folder.trim() === '' ? t('session.attachNeedsFolder') : undefined}
                    onSend={async (prompt, attachments) => {
                        if (creatingRef.current) return false;
                        creatingRef.current = true;
                        setCreating(true);
                        try {
                            if (project && onSendToProject) return await onSendToProject(project.id, prompt);
                            return await onCreate(folder.trim(), prompt, mode, { ...launch }, attachments, effort);
                        } finally {
                            creatingRef.current = false;
                            setCreating(false);
                        }
                    }}
                    leftSlot={project ? undefined : (
                        <>
                            <ThreadSettingsPickers folder show="model" value={launch} permissionMode={mode} modes={permissionModes}
                                disabled={creating} onLaunchChange={setLaunch} onPermissionChange={setMode} />
                            <EffortPicker value={effort} disabled={creating}
                                onChange={(value) => setEffort(value as components['schemas']['EffortRequest']['effort'])} />
                            <ThreadSettingsPickers folder show="permission" value={launch} permissionMode={mode} modes={permissionModes}
                                disabled={creating} onLaunchChange={setLaunch} onPermissionChange={setMode} />
                        </>
                    )}
                />
            </Box>
        </Box>
    );
}

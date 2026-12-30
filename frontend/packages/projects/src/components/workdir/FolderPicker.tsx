import { useState } from 'react';
import { ButtonBase, Divider, Menu, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceItem } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { folderName } from '../../utils/format';
import { composerPickerLabelSx, composerPickerSx } from '../composerPicker';
import { Add, ExpandMore, FolderOpen, Stack } from '../icons';
import { fontWeights } from '@tingly/ui/theme/text';

interface Props {
    value: string;
    onChange: (path: string) => void;
    /** The known folders' paths. */
    folders: string[];
    /** Shows "New Workdir" at the end of the list. */
    onAddFolder?: () => void;
    disabled?: boolean;
    /** Projects that can take the text instead: their coordinator gets it. A project's value is `project:<id>` (`projectTarget`). */
    projects?: TargetProject[];
    /** Lists one kind only (the start box's mode switch names the other); unset lists both. */
    kind?: 'project' | 'folder';
    /** Shows "New project" at the end of the projects, as `onAddFolder` does for folders. */
    onNewProject?: () => void;
}

/** A project the start box can send to. */
export interface TargetProject {
    id: string;
    name: string;
    goal?: string;
}

/** The picker value that names a project. */
export const projectTarget = (id: string) => `project:${id}`;
/** The project a picker value names, if it names one. */
export const targetProjectId = (value: string): string | null => (value.startsWith('project:') ? value.slice('project:'.length) : null);

/**
 * The first picker in a new session's message box: the folder it works in,
 * named by its folder name (the full path on hover and in the list). Pick a
 * known folder, or "New Workdir" for the same dialog the sidebar and the
 * Workdirs page open (one way to add a folder everywhere, not a path box here).
 */
const NO_PROJECTS: TargetProject[] = [];

export function FolderPicker({ value, onChange, folders, onAddFolder, disabled, projects = NO_PROJECTS, kind, onNewProject }: Props) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const close = () => setAnchor(null);
    const pick = (path: string) => {
        if (!disabled) onChange(path);
        close();
    };
    const projectId = targetProjectId(value);
    const project = projectId ? projects.find((p) => p.id === projectId) : undefined;
    const label = project ? project.name : value && !projectId ? folderName(value) : t('session.chooseFolder');
    const showProjects = kind !== 'folder';
    const showFolders = kind !== 'project';
    const grouped = !kind && projects.length > 0;
    const groupSx = { px: 2, pt: 0.75, pb: 0.25, fontSize: fontSizes.micro, fontWeight: fontWeights.semibold, color: 'text.secondary' } as const;

    return (
        <>
            <ButtonBase
                disabled={disabled}
                onClick={(e) => setAnchor(e.currentTarget)}
                title={project ? project.goal || project.name : value || undefined}
                aria-label={`${t(project ? 'session.project' : 'session.folder')}: ${label}`}
                aria-haspopup="menu"
                sx={{ ...composerPickerSx, display: 'inline-flex', alignItems: 'center', gap: 0.5, py: { xs: 0.75, md: 0.5 }, color: value ? 'text.primary' : 'text.secondary', fontWeight: fontWeights.medium }}
            >
                {project ? <Stack /> : <FolderOpen />}
                <Typography noWrap sx={{ ...composerPickerLabelSx, fontSize: fontSizes.base, fontWeight: 'inherit', maxWidth: 220 }}>{label}</Typography>
                <ExpandMore sx={{ fontSize: '16px !important' }} />
            </ButtonBase>
            <Menu
                anchorEl={anchor}
                open={!!anchor && !disabled}
                onClose={close}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
                slotProps={{ paper: { sx: { minWidth: 300, maxWidth: 440 } } }}
            >
                {grouped && <Typography sx={groupSx}>{t('session.targetProjects')}</Typography>}
                {showProjects && projects.map((p) => (
                    <MenuChoiceItem key={p.id} selected={projectTarget(p.id) === value} onClick={() => pick(projectTarget(p.id))}
                        icon={<Stack fontSize="small" />}
                        label={p.name}
                        description={p.goal}
                        labelSx={{ fontSize: fontSizes.md }}
                        descriptionSx={{ fontSize: fontSizes.micro }} />
                ))}
                {showProjects && onNewProject && (
                    <>
                        {projects.length > 0 && <Divider />}
                        <MenuChoiceItem onClick={() => { close(); onNewProject(); }}
                            icon={<Add fontSize="small" />}
                            label={t('session.newProject')}
                            labelSx={{ fontSize: fontSizes.md }} />
                    </>
                )}
                {grouped && <Divider />}
                {grouped && <Typography sx={groupSx}>{t('session.targetFolders')}</Typography>}
                {showFolders && folders.map((path) => (
                    <MenuChoiceItem key={path} selected={path === value} onClick={() => pick(path)}
                        label={folderName(path)}
                        description={path}
                        labelSx={{ fontSize: fontSizes.md }}
                        descriptionSx={{ fontFamily: fontMono, fontSize: fontSizes.micro }} />
                ))}
                {showFolders && folders.length > 0 && <Divider />}
                {showFolders && onAddFolder && (
                    <MenuChoiceItem onClick={() => { close(); onAddFolder(); }}
                        icon={<Add fontSize="small" />}
                        label={t('workdir.add')}
                        labelSx={{ fontSize: fontSizes.md }} />
                )}
            </Menu>
        </>
    );
}

// The Projects panel's sidebar: @tingly/projects' ProjectsSidebar (the user's
// projects and working folders) with Tingly Box's host wiring, plus the
// Remote section (.design/remote-hosts.md).
// Lazy-loaded by the nav (useActivityItems), like the Projects pages.
import { useState } from 'react';
import { ProjectsHostProvider, ProjectsSidebar, type ProjectsSidebarSection } from '@tingly/projects';
import { projectsHost } from './projectsHost';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Folder, FolderOpen, Robot } from '@/components/icons';
import StatusDot from '@tingly/ui/components/StatusDot';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { Typography } from '@mui/material';
import { useRemoteHosts, useRemoteHostsFlag } from '@/features/remoteHosts/useRemoteHosts';
import { remoteStateTone } from '@/features/remoteHosts/RemoteStateLabel';
import type { RemoteHostStatus } from '@/features/remoteHosts/types';
import RemoteHostDialog from '@/pages/remoteHosts/RemoteHostDialog';
import RemoteProjectsDialog from '@/pages/remoteHosts/RemoteProjectsDialog';
import { remoteBackend, rememberHostNames, remoteRef } from '@/pages/remoteHosts/remoteBackend';

interface ProjectsNavProps {
    onNavigate?: () => void;
}

const ProjectsNav = ({ onNavigate }: ProjectsNavProps) => {
    const { pathname, search } = useLocation();
    const params = new URLSearchParams(search);
    const navigate = useNavigate();
    const { t } = useTranslation();
    const remoteEnabled = useRemoteHostsFlag();
    const { hosts, reload } = useRemoteHosts(remoteEnabled === true);
    // A split pane opened by ref names its host as the nav last listed it.
    if (hosts) rememberHostNames(hosts);
    const [editing, setEditing] = useState<RemoteHostStatus | 'add' | null>(null);
    const [picker, setPicker] = useState<RemoteHostStatus | null>(null);

    // The bot page is the IM page: bots, their chats and where each is bound.
    const imRow = { label: t('layout.imBots', { defaultValue: 'IM Bots' }), icon: <Robot />, selected: pathname.startsWith('/bots') };

    // Each host is a group header of the same line as "Projects", with the
    // projects the user chose to show under it (a local subscription list).
    const remoteSection: ProjectsSidebarSection | undefined = remoteEnabled ? {
        key: 'remote-hosts',
        title: t('remoteHosts.section'),
        action: { label: t('remoteHosts.add'), onClick: () => setEditing('add') },
        rows: [],
        groups: (hosts ?? []).map((host) => {
            const chosen = host.projects ?? [];
            const hostPath = `/remote-hosts/${host.id}`;
            return {
                key: host.id,
                // The section header already says Remote; the row must fit, so
                // the header names the host and the tooltip carries the prefix.
                title: host.name,
                hint: `${t('remoteHosts.section')} · ${host.name} · ${host.ssh} · ${t(`remoteHosts.state.${host.state}`)}`,
                to: hostPath,
                selected: pathname === hostPath,
                foldKey: `remote.${host.id}`,
                end: (
                    <>
                        <StatusDot tone={remoteStateTone(host.state)} />
                        <Typography component="span" sx={{ fontSize: fontSizes.micro, color: 'text.disabled', whiteSpace: 'nowrap' }}>
                            {t('remoteHosts.projectsCount', { count: chosen.length })}
                        </Typography>
                    </>
                ),
                action: { label: t('remoteHosts.chooseProjects'), onClick: () => setPicker(host) },
                rows: chosen.map((project) => {
                    // A folder opens on its folder page, like a local workdir;
                    // one chosen before paths were kept goes by id (the
                    // project page sends it on).
                    const folder = project.type === 'folder' && project.path ? `${hostPath}/folder?path=${encodeURIComponent(project.path)}` : '';
                    const to = folder || `${hostPath}/projects/${project.id}`;
                    return {
                        key: project.id,
                        label: project.name,
                        title: project.type === 'folder' ? t('remoteHosts.workdir') : t('remoteHosts.project'),
                        icon: project.type === 'folder' ? <Folder /> : <FolderOpen />,
                        to,
                        selected: folder ? pathname === `${hostPath}/folder` && params.get('path') === project.path : pathname === to,
                    };
                }),
                emptyAction: { label: t('remoteHosts.addProjects'), onClick: () => setPicker(host) },
                // Connected: the same live rows as local ones, from the host's
                // own list — status dots, and folders that unfold into their
                // sessions. Offline: the plain rows above.
                live: host.state === 'online' ? {
                    api: remoteBackend(host.id),
                    ref: (id: string) => remoteRef(host.id, id),
                    chosen,
                    projectTo: (id: string) => `${hostPath}/projects/${id}`,
                    folderTo: (path: string) => `${hostPath}/folder?path=${encodeURIComponent(path)}`,
                    selectedProject: pathname.startsWith(`${hostPath}/projects/`) ? pathname.slice(`${hostPath}/projects/`.length) : undefined,
                    openFolder: pathname === `${hostPath}/folder` ? params.get('path') ?? '' : undefined,
                    openSession: pathname === `${hostPath}/folder` ? params.get('session') : null,
                } : undefined,
            };
        }),
        empty: hosts ? t('remoteHosts.empty') : undefined,
    } : undefined;

    return (
        <ProjectsHostProvider host={projectsHost}>
            <ProjectsSidebar
                showProjects
                showWorkdirs
                imRow={imRow}
                sections={remoteSection ? [remoteSection] : []}
                onNavigate={onNavigate}
            />
            <RemoteHostDialog
                open={editing !== null}
                host={editing && editing !== 'add' ? editing : undefined}
                onClose={() => setEditing(null)}
                onSaved={(saved) => {
                    setEditing(null);
                    void reload();
                    navigate(`/remote-hosts/${saved.id}`);
                    onNavigate?.();
                }}
            />
            <RemoteProjectsDialog
                open={picker !== null}
                host={picker}
                onClose={() => setPicker(null)}
                onSaved={(saved) => {
                    setPicker(null);
                    void reload();
                }}
            />
        </ProjectsHostProvider>
    );
};

export default ProjectsNav;

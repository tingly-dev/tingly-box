// The Projects panel's sidebar: @tingly/projects' ProjectsSidebar (the user's
// projects and working folders) with Tingly Box's host wiring, plus the
// Remote section (.design/remote-hosts.md).
// Lazy-loaded by the nav (useActivityItems), like the Projects pages.
import { useState } from 'react';
import { groupHref, ProjectsHostProvider, ProjectsSidebar, type ProjectsSidebarSection } from '@tingly/projects';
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
    const [editing, setEditing] = useState<RemoteHostStatus | 'add' | null>(null);
    const [picker, setPicker] = useState<RemoteHostStatus | null>(null);

    // A host's folder page is the folder page with ?host= (D14).
    const onFolder = (hostId: string, path?: string) => pathname === '/projects/folder' && params.get('host') === hostId && (path === undefined || params.get('path') === path);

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
                    // The server lists a host's projects as `<host>~<id>`
                    // and opens them in the ordinary pages (D14). A folder
                    // opens on the folder page for that host, like a local
                    // workdir; one chosen before paths were kept goes by id
                    // (the project page sends it on).
                    const id = `${host.id}~${project.id}`;
                    const folder = project.type === 'folder' && project.path ? groupHref(projectsHost.paths.folder(project.path, host.id), id) : '';
                    const to = folder || projectsHost.paths.project(id);
                    return {
                        key: id,
                        label: project.name,
                        title: project.type === 'folder' ? t('remoteHosts.workdir') : t('remoteHosts.project'),
                        icon: project.type === 'folder' ? <Folder /> : <FolderOpen />,
                        to,
                        selected: folder ? onFolder(host.id, project.path) && (params.get('group')
                            ? params.get('group') === id
                            : chosen.find((p) => p.type === 'folder' && p.path === project.path)?.id === project.id) : pathname === to,
                    };
                }),
                emptyAction: { label: t('remoteHosts.addProjects'), onClick: () => setPicker(host) },
                // Connected: the same live rows as local ones, from the host's
                // own list — status dots, and folders that unfold into their
                // sessions. Offline: the plain rows above.
                live: host.state === 'online' ? {
                    chosen: chosen.map((p) => ({ ...p, id: `${host.id}~${p.id}` })),
                    projectTo: projectsHost.paths.project,
                    folderTo: (path: string, id?: string) => groupHref(projectsHost.paths.folder(path, host.id), id),
                    selectedProject: pathname.startsWith('/projects/') ? decodeURIComponent(pathname.slice('/projects/'.length)) : undefined,
                    openFolder: onFolder(host.id) ? params.get('path') ?? '' : undefined,
                    openGroup: onFolder(host.id) ? params.get('group') ?? undefined : undefined,
                    openSession: onFolder(host.id) ? params.get('session') : null,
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

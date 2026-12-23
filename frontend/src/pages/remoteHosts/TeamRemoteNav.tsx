// The Team sidebar's Remote tree (.design/team-remote-hosts.md §4, G9): below
// this box's Team rows, which stay as they are, each remote host is a group
// header of the same line as the Workspace's Remote section (status dot, name
// to the host page, fold) with the Teams chosen on it underneath. It is the
// Projects sidebar's section component, so both read alike; lazy, so
// @tingly/projects stays out of the eager bundle.
import { useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ProjectsHostProvider, ProjectsSidebar, type ProjectsSidebarSection } from '@tingly/projects';
import StatusDot from '@tingly/ui/components/StatusDot';
import { Users } from '@/components/icons';
import { useTeamContext } from '@/contexts/TeamContext';
import { useRemoteHosts } from '@/features/remoteHosts/useRemoteHosts';
import { remoteStateTone } from '@/features/remoteHosts/RemoteStateLabel';
import type { RemoteHostStatus } from '@/features/remoteHosts/types';
import { teamPath } from '@/utils/team';
import RemoteHostDialog from './RemoteHostDialog';
import { projectsHost } from '@/pages/projects/projectsHost';

export default function TeamRemoteNav({ onNavigate }: { onNavigate?: () => void }) {
    const { t } = useTranslation();
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const { teams } = useTeamContext();
    const { hosts, reload } = useRemoteHosts(true);
    const [adding, setAdding] = useState(false);

    const section: ProjectsSidebarSection = {
        key: 'team-remote-hosts',
        title: t('remoteHosts.section'),
        action: { label: t('remoteHosts.add'), onClick: () => setAdding(true) },
        rows: [],
        groups: (hosts ?? []).map((host: RemoteHostStatus) => {
            const hostPath = `/remote-hosts/${host.id}`;
            return {
                key: host.id,
                title: host.name,
                hint: `${t('remoteHosts.section')} · ${host.name} · ${host.ssh} · ${t(`remoteHosts.state.${host.state}`)}`,
                to: hostPath,
                selected: pathname === hostPath,
                foldKey: `team-remote.${host.id}`,
                foldAtEnd: true,
                start: <StatusDot tone={remoteStateTone(host.state)} />,
                rows: (host.teams ?? []).map((ref) => {
                    // The merged Team list has the host's current name; the ref
                    // keeps the last one for an offline host.
                    const live = teams.find((team) => team.id === `${host.id}~${ref.id}`);
                    const to = teamPath({ slug: ref.slug, is_default: !!ref.is_default, origin: { host_id: host.id, host_name: host.name, state: host.state } });
                    return {
                        key: ref.id,
                        label: live?.name ?? ref.name,
                        icon: <Users />,
                        to,
                        selected: pathname === to,
                    };
                }),
                // No Teams chosen yet: the way to choose some is the host page.
                emptyAction: { label: t('remoteHosts.addTeams'), onClick: () => { navigate(hostPath); onNavigate?.(); } },
            };
        }),
        empty: hosts ? t('remoteHosts.empty') : undefined,
    };

    return (
        <ProjectsHostProvider host={projectsHost}>
            <ProjectsSidebar showProjects={false} showWorkdirs={false} showIm={false} sections={[section]} onNavigate={onNavigate} />
            <RemoteHostDialog
                open={adding}
                onClose={() => setAdding(false)}
                onSaved={(saved) => {
                    setAdding(false);
                    void reload();
                    navigate(`/remote-hosts/${saved.id}`);
                    onNavigate?.();
                }}
            />
        </ProjectsHostProvider>
    );
}

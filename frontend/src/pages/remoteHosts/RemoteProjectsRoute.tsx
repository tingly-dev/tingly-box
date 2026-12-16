// A remote host's Projects pages: the same @tingly/projects pages as this
// box's own (ProjectsRoute), scoped to the host's Projects API through the
// local proxy (.design/remote-hosts.md D13). Every request still goes through
// this box's fetch and auth; the remote token stays on the server.
import { useMemo, useRef, type ReactNode } from 'react';
import { Link as RouterLink, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Alert, Box, Button, CircularProgress } from '@mui/material';
import { ProjectsHostProvider } from '@tingly/projects';
import { remoteProjectsHost } from './remoteBackend';
import { RemoteStateLabel } from '@/features/remoteHosts/RemoteStateLabel';
import { useRemoteHosts } from '@/features/remoteHosts/useRemoteHosts';
import { remoteHostPath } from '@/features/remoteHosts/paths';

const FILL = { flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' } as const;

function HostGate({ hostId, children }: { hostId: string; children: ReactNode }) {
    const { t } = useTranslation();
    const { hosts } = useRemoteHosts(true);
    const host = hosts?.find((h) => h.id === hostId);
    const name = host?.name;
    const projectsHost = useMemo(() => remoteProjectsHost(hostId, name), [hostId, name]);
    const online = host?.state === 'online';
    // Once the pages are up they stay mounted through a reconnect (drafts,
    // scroll and the open thread survive); requests meanwhile fail closed.
    const shown = useRef(false);
    if (online) shown.current = true;

    if (!hosts) return <Box sx={{ p: 4, display: 'flex', justifyContent: 'center' }}><CircularProgress size={24} /></Box>;
    if (!host) {
        return (
            <Box sx={{ maxWidth: 720, mx: 'auto', pt: 3, px: 2 }}>
                <Alert severity="warning">{t('remoteHosts.hostMissing')}</Alert>
            </Box>
        );
    }
    const banner = !online && (
        <Alert
            severity={host.state === 'reconnecting' || host.state === 'connecting' ? 'info' : 'warning'}
            icon={false}
            sx={{ mx: 2, mt: 2 }}
            action={<Button color="inherit" size="small" component={RouterLink} to={remoteHostPath(hostId)}>{t('remoteHosts.openHost')}</Button>}
        >
            <Box sx={{ display: 'flex', gap: 1, alignItems: 'center', flexWrap: 'wrap' }}>
                <span>{host.name}</span>
                <RemoteStateLabel state={host.state} />
            </Box>
        </Alert>
    );
    // The same area a local Projects page gets (Layout's full-height column):
    // the banner takes its line, the page the rest.
    return (
        <Box sx={FILL}>
            {banner}
            {shown.current && <Box sx={FILL}><ProjectsHostProvider host={projectsHost}>{children}</ProjectsHostProvider></Box>}
        </Box>
    );
}

export default function RemoteProjectsRoute({ children }: { children: ReactNode }) {
    const { hostId = '' } = useParams();
    // Keyed by host: no state, cache or callback of one host's pages carries
    // over to another's.
    return <HostGate key={hostId} hostId={hostId}>{children}</HostGate>;
}

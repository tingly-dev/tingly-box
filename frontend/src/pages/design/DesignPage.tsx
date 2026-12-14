import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { Alert, Button, CircularProgress } from '@mui/material';
import { useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { connect, readProjects } from '@/features/design/client';
import { setDesignProjects, useDesignProjects } from '@/features/design/projects';
// @ts-ignore Optional until the public SDK release.
import { backendSupports, type Health } from '@tingly-dev/tingly-design/contract';
import { ProjectManager, type Capability } from './ProjectManager';

const Editor = lazy(() => import('./Editor'));
export default function DesignPage({ view = 'all' }: { view?: 'all' | 'new' | 'trash' }) {
    const { t } = useTranslation();
    const { project } = useParams();
    const navigate = useNavigate();
    const projects = useDesignProjects();
    const [client, setClient] = useState<Awaited<ReturnType<typeof connect>>>();
    const [health, setHealth] = useState<Health>();
    const generation = useRef(0);
    const load = useCallback(async (sdk: Awaited<ReturnType<typeof connect>>) => {
        const key = ++generation.current;
        const { info, list } = await readProjects(sdk);
        if (key !== generation.current) return;
        setHealth(info);
        setDesignProjects(list);
        setClient(current => current ?? sdk);
    }, []);
    const [failed, setFailed] = useState(false);
    const [attempt, retry] = useState(0);
    useEffect(() => {
        let active = true;
        const refresh = async () => {
            try {
                const sdk = await connect();
                if (active) await load(sdk);
                if (active) setFailed(false);
            } catch { if (active) setFailed(true); }
        };
        void refresh();
        const renew = () => { if (!document.hidden) void refresh(); };
        const timer = window.setInterval(renew, 15 * 60_000);
        document.addEventListener('visibilitychange', renew);
        return () => { active = false; generation.current++; window.clearInterval(timer); document.removeEventListener('visibilitychange', renew); };
    }, [attempt, load]);
    const open = (name: string | null) => navigate(name ? `/design/${encodeURIComponent(name)}` : '/design');
    if (failed) return <Alert severity="error" action={<Button onClick={() => retry(n => n + 1)}>{t('designWorkspace.retry')}</Button>}>{t('designWorkspace.error')}</Alert>;
    if (!client) return <CircularProgress />;
    if (project) return <Suspense fallback={<CircularProgress />}><Editor key={project} client={client} project={project} open={open} /></Suspense>;
    const caps = health?.backendCapabilities;
    const can = (key: Capability) => Boolean(caps && backendSupports(caps, key) &&
        (key === 'trash' || backendSupports(caps, 'write')));
    return <ProjectManager key={view} view={view} switchView={trash => navigate(trash ? '/design/trash/list' : '/design')} api={client} projects={projects} can={can} open={open} refresh={() => load(client)} />;
}

// One bridge per application layout, shared by all routes. Wait for the
// host's authenticated fetch and event source before joining the stream.
import { useLayoutEffect } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { notify } from '@tingly/ui/utils/notify';
import { useProjectsHost } from '../host/ProjectsHost';
import { detachNotificationUi, setNotificationUi } from './engine';

export function NotificationsBridge(): null {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    // Subscribe to navigation so an already visible toast is withdrawn on arrival.
    useLocation();
    const { paths } = useProjectsHost();
    useLayoutEffect(() => {
        setNotificationUi({
            t: (key, values) => t(key, values as Record<string, string>),
            navigate: (to) => void navigate(to),
            // Browser history advances before lazy route content commits. Read
            // the live target even for events in that short transition.
            get location() { return window.location.pathname + window.location.search; },
            toast: notify,
            paths,
        });
    });
    useLayoutEffect(() => detachNotificationUi, []);
    return null;
}

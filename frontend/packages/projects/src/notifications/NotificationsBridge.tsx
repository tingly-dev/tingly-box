// One bridge per application layout, shared by all routes. Wait for the
// host's authenticated fetch and event source before joining the stream.
import { useLayoutEffect } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { notify } from '@tingly/ui/utils/notify';
import { useProjectsHost } from '../host/ProjectsHost';
import { detachNotificationUi, setNotificationUi } from './engine';
import { OPEN_EXACT, routeIntoSplit } from '../utils/splitView';

export function NotificationsBridge(): null {
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    // Subscribe to navigation so an already visible toast is withdrawn on arrival.
    useLocation();
    const { paths } = useProjectsHost();
    useLayoutEffect(() => {
        setNotificationUi({
            t: (key, values) => t(key, values as Record<string, string>),
            // With two projects shown, a thread of either opens in its own pane, the other one staying.
            // The target is exact: a remembered grid brought back on arrival keeps it (the conversation
            // included) instead of the pane's last thread.
            navigate: (to) => void navigate(routeIntoSplit(window.location.pathname + window.location.search, to, paths.project), { state: OPEN_EXACT }),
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

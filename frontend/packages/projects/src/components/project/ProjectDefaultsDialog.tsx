import { useApi } from '../../client/scope';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { unwrap, type Project } from '../../client';
import { useNotify } from '../../hooks/useNotify';
import { ProjectSettingsDialog, type SettingsTab } from './ProjectSettingsDialog';

/** The project defaults: the settings dialog in its defaults mode, over the
 * defaults read when it opens (.design/project-defaults.md in projects/). */
export function ProjectDefaultsDialog({ open, onClose, onChanged }: { open: boolean; onClose: () => void; onChanged?: (d: Project) => void }) {
    const { api } = useApi();
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [defaults, setDefaults] = useState<Project | null>(null);
    const [tab, setTab] = useState<SettingsTab>('basic');

    useEffect(() => {
        if (!open) return;
        setTab('basic');
        let alive = true;
        unwrap(api.GET('/api/v1/projects/defaults'))
            .then((r) => { if (alive) setDefaults(r.defaults); })
            .catch((e: Error) => { notify(`${t('projectDefaults.loadFailed')}: ${e.message}`, 'error'); onClose(); });
        return () => { alive = false; };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open]);

    if (!defaults) return null;
    return (
        <ProjectSettingsDialog defaults project={defaults} open={open} tab={tab} onTab={setTab} onClose={onClose}
            onChanged={(d) => { setDefaults(d); onChanged?.(d); }} memoryKey={0} />
    );
}

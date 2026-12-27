import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, onHost, unwrap, type Project } from '../../../client';
import { MachineProvider } from '../../../host/machine';
import { useNotify } from '../../../hooks/useNotify';
import { ProjectSettingsDialog, type SettingsTab } from './ProjectSettingsDialog';

/** The project defaults: the settings dialog in its defaults mode, over the
 * defaults read when it opens (.design/project-defaults.md in projects/). */
/** `host` edits a remote host's defaults (D14); this machine's by default. */
export function ProjectDefaultsDialog({ open, onClose, onChanged, host }: { open: boolean; onClose: () => void; onChanged?: (d: Project) => void; host?: string }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [defaults, setDefaults] = useState<Project | null>(null);
    const [tab, setTab] = useState<SettingsTab>('basic');

    useEffect(() => {
        if (!open) return;
        setTab('basic');
        let alive = true;
        unwrap(api.GET('/api/v1/projects/defaults', onHost(host)))
            .then((r) => { if (alive) setDefaults(r.defaults); })
            .catch((e: Error) => { notify(`${t('projectDefaults.loadFailed')}: ${e.message}`, 'error'); onClose(); });
        return () => { alive = false; };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open]);

    if (!defaults) return null;
    return (
        <MachineProvider host={host}>
            <ProjectSettingsDialog defaults project={defaults} open={open} tab={tab} onTab={setTab} onClose={onClose}
                onChanged={(d) => { setDefaults(d); onChanged?.(d); }} memoryKey={0} />
        </MachineProvider>
    );
}

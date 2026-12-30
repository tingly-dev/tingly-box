import { useState } from 'react';
import { IconToggleGroup } from '@tingly/ui/components/IconToggleGroup';
import { useTranslation } from 'react-i18next';
import { readLocal, writeLocal } from '../../../utils/storage';
import { ViewList, ViewTree } from '../../icons';

/** The changed files as a folder tree, or as one flat list. */
export type DiffListMode = 'tree' | 'list';
const MODE_KEY = 'diff.listMode';

/** Remembered per browser; the tree until chosen (a flat list of hundreds of
 * files is a wall of base names, and a small change is nearly flat as a tree anyway). */
export function useDiffListMode(): [DiffListMode, (m: DiffListMode) => void] {
    const [mode, setMode] = useState<DiffListMode>(() => (readLocal(MODE_KEY) === 'list' ? 'list' : 'tree'));
    return [mode, (m) => {
        writeLocal(MODE_KEY, m);
        setMode(m);
    }];
}

export function DiffListSwitch({ mode, onChange }: { mode: DiffListMode; onChange: (m: DiffListMode) => void }) {
    const { t } = useTranslation('projects');
    return (
        <IconToggleGroup
            ariaLabel={t('thread.diff.view.label')}
            value={mode}
            onChange={onChange}
            options={[
                { value: 'tree', label: t('thread.diff.view.tree'), icon: <ViewTree /> },
                { value: 'list', label: t('thread.diff.view.list'), icon: <ViewList /> },
            ]}
        />
    );
}

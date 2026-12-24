import { useState } from 'react';
import { Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { usePlacement } from '../../hooks/usePlacement';
import { PlacementMenu } from '../workspace/PlacementMenu';
import { ChevronRight, LayoutIcon, MoreHoriz, Pause, PlayArrow, Refresh, SentFiles, Star, StarBorder, Terminal } from '../icons';

/** Layout replaces More at the same anchor; the pane toggle stays in the header. */
export function ProjectMoreMenu({ placement, starred, paused, onFiles, onImport, onStar, onPause, onRestart, restarting }: {
    placement?: ReturnType<typeof usePlacement>;
    starred: boolean;
    paused: boolean;
    onFiles: () => void;
    /** Opens the dialog that loads a local terminal session. */
    onImport: () => void;
    onStar: () => void;
    /** Pauses or resumes the project, the same switch as in settings. */
    onPause: () => void;
    onRestart: () => void;
    restarting: boolean;
}) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [layout, setLayout] = useState(false);
    const close = () => { setAnchor(null); setLayout(false); };
    const run = (fn: () => void) => () => {
        close();
        fn();
    };
    return (
        <>
            <Tooltip title={t('project.more')}>
                <IconButton size="small" onClick={(e) => { setLayout(false); setAnchor(e.currentTarget); }} aria-label={t('project.more')} aria-haspopup="menu" aria-expanded={!!anchor && (!layout || !!placement)}>
                    <MoreHoriz fontSize="small" />
                </IconButton>
            </Tooltip>
            <Menu anchorEl={anchor} open={!!anchor && !layout} onClose={close} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                {placement && (
                    <MenuItem aria-haspopup="menu" onClick={() => setLayout(true)}>
                        <ListItemIcon><LayoutIcon fontSize="small" /></ListItemIcon>
                        <ListItemText>{t('placement.title')}</ListItemText>
                        <ChevronRight fontSize="small" color="action" />
                    </MenuItem>
                )}
                <MenuItem onClick={run(onFiles)}>
                    <ListItemIcon><SentFiles fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('sentFiles.open')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={run(onImport)}>
                    <ListItemIcon><Terminal fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('session.loadLocal')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={run(onStar)}>
                    <ListItemIcon>{starred ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}</ListItemIcon>
                    <ListItemText>{starred ? t('common.unstar') : t('common.star')}</ListItemText>
                </MenuItem>
                <Divider />
                <MenuItem onClick={run(onPause)}>
                    <ListItemIcon>{paused ? <PlayArrow fontSize="small" /> : <Pause fontSize="small" />}</ListItemIcon>
                    <ListItemText>{paused ? t('projectSettings.resume') : t('projectSettings.pause')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={run(onRestart)} disabled={restarting}>
                    <ListItemIcon><Refresh fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('conversation.restart')}</ListItemText>
                </MenuItem>
            </Menu>
            {placement && <PlacementMenu anchor={layout ? anchor : null} onClose={close} placement={placement} />}
        </>
    );
}

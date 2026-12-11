import { useState } from 'react';
import { Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MoreHoriz, Refresh, SentFiles, Star, StarBorder } from '../icons';

/**
 * The project header's less frequent actions behind one "⋯"
 * (`.design/projects-main-layout.md` 2.3): the files the threads sent, the
 * star, and restarting the coordinator, which sits below a divider so it is
 * not one misclick away from the star.
 */
export function ProjectMoreMenu({ starred, onFiles, onStar, onRestart, restarting }: {
    starred: boolean;
    onFiles: () => void;
    onStar: () => void;
    onRestart: () => void;
    restarting: boolean;
}) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const run = (fn: () => void) => () => {
        setAnchor(null);
        fn();
    };
    return (
        <>
            <Tooltip title={t('project.more')}>
                <IconButton size="small" onClick={(e) => setAnchor(e.currentTarget)} aria-label={t('project.more')} aria-haspopup="menu" aria-expanded={!!anchor}>
                    <MoreHoriz fontSize="small" />
                </IconButton>
            </Tooltip>
            <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                <MenuItem onClick={run(onFiles)}>
                    <ListItemIcon><SentFiles fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('sentFiles.open')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={run(onStar)}>
                    <ListItemIcon>{starred ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}</ListItemIcon>
                    <ListItemText>{starred ? t('common.unstar') : t('common.star')}</ListItemText>
                </MenuItem>
                <Divider />
                <MenuItem onClick={run(onRestart)} disabled={restarting}>
                    <ListItemIcon><Refresh fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('conversation.restart')}</ListItemText>
                </MenuItem>
            </Menu>
        </>
    );
}

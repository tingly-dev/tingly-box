import { useState } from 'react';
import { Divider, ListItemIcon, ListItemText, Menu, MenuItem } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type Conversation } from '../client';
import { Delete, Edit, Star, StarBorder } from './icons';
import { useNotify } from '../hooks/useNotify';
import { useAppData } from '../contexts/AppDataContext';
import { ConfirmDialog } from './ConfirmDialog';
import { RenameDialog } from './RenameDialog';

type ChatLike = Pick<Conversation, 'id' | 'title' | 'starred'>;

interface Props {
    chat: ChatLike;
    anchorEl: HTMLElement | null;
    onClose: () => void;
    onChanged?: (c: Conversation) => void;
    onDeleted?: () => void;
}

/** Star / rename / delete a chat. */
export function ChatActionsMenu({ chat, anchorEl, onClose, onChanged, onDeleted }: Props) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const { refresh } = useAppData();
    const [renaming, setRenaming] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const patch = async (body: { title?: string; starred?: boolean }) => {
        try {
            const c = await unwrap(api.PATCH('/api/v1/conversations/{id}', { params: { path: { id: chat.id } }, body }));
            onChanged?.(c);
            refresh();
            return c;
        } catch (e) {
            notify((e as Error).message, 'error');
            throw e;
        }
    };

    const act = (fn: () => void) => () => {
        onClose();
        fn();
    };

    return (
        <>
            <Menu anchorEl={anchorEl} open={!!anchorEl} onClose={onClose}>
                <MenuItem onClick={act(() => void patch({ starred: !chat.starred }))}>
                    <ListItemIcon>{chat.starred ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}</ListItemIcon>
                    <ListItemText>{chat.starred ? t('common.unstar') : t('common.star')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={act(() => setRenaming(true))}>
                    <ListItemIcon><Edit fontSize="small" /></ListItemIcon>
                    <ListItemText>{t('common.rename')}</ListItemText>
                </MenuItem>
                <Divider />
                <MenuItem onClick={act(() => setDeleting(true))} sx={{ color: 'error.main' }}>
                    <ListItemIcon><Delete fontSize="small" color="error" /></ListItemIcon>
                    <ListItemText>{t('common.delete')}</ListItemText>
                </MenuItem>
            </Menu>

            <RenameDialog open={renaming} title={t('chat.renameTitle')} initial={chat.title} allowEmpty
                onClose={() => setRenaming(false)} onSave={(title) => patch({ title })} />

            <ConfirmDialog
                open={deleting}
                title={t('chat.deleteTitle')}
                message={t('chat.deleteMessage', { title: chat.title || t('chat.untitled') })}
                confirmLabel={t('common.delete')}
                danger
                onClose={() => setDeleting(false)}
                onConfirm={() => {
                    unwrap(api.DELETE('/api/v1/conversations/{id}', { params: { path: { id: chat.id } } }))
                        .then(() => {
                            refresh();
                            onDeleted?.();
                        })
                        .catch((e: Error) => notify(e.message, 'error'));
                }}
            />
        </>
    );
}

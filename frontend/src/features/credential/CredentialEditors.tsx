// Option B of .design/credentials-section.md: a tool credential is edited here
// with the form its feature already uses, writing to the same store. Each
// editor mounts only while open, so the page itself loads nothing but the
// credentials list.
import { useCallback, useEffect, useId, useState } from 'react';
import { Dialog, DialogContent } from '@mui/material';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import WebToolSettingsForm from '@/features/webtool/WebToolSettingsForm';
import BotConfigDialog from '@/features/bots/BotConfigDialog';
import { useNotify } from '@/hooks/useNotify';
import { remoteHostsApi } from '@/features/remoteHosts/api';
import type { RemoteHostStatus } from '@/features/remoteHosts/types';
import RemoteHostDialog from '@/features/remoteHosts/RemoteHostDialog';
import MCPSourceDrawer from '@/features/mcp/MCPSourceDrawer';
import { useMCPWorkspace } from '@/features/mcp/useMCPWorkspace';
import { useBotList } from '@/features/bots/useBotList';

export type EditTarget =
    | { kind: 'webtool' }
    | { kind: 'mcp'; sourceId: string }
    | { kind: 'bot'; uuid: string; platform: string }
    | { kind: 'remote'; hostId: string };

interface EditorProps {
    onClose: () => void;
    /** After a save: the list re-reads its rows. */
    onSaved: () => void;
}

function WebToolEditor({ onClose, onSaved }: EditorProps) {
    const { t } = useTranslation();
    const titleId = useId();
    return (
        <Dialog open onClose={onClose} maxWidth="md" fullWidth aria-labelledby={titleId}>
            <DialogHeader title={t('webToolRows.dialogTitle')} titleId={titleId} closeLabel={t('common.close')} onClose={onClose} />
            <DialogContent>
                <WebToolSettingsForm onSaved={() => { onSaved(); onClose(); }} />
            </DialogContent>
        </Dialog>
    );
}

function MCPEditor({ sourceId, onClose, onSaved }: EditorProps & { sourceId: string }) {
    const ws = useMCPWorkspace();
    const close = () => { onSaved(); onClose(); };
    return <MCPSourceDrawer ws={ws} selectedId={ws.loading ? null : sourceId} onClose={close} />;
}

function BotEditor({ uuid, platform, onClose, onSaved }: EditorProps & { uuid: string; platform: string }) {
    const notify = useNotify();
    const show = useCallback((message: string, severity: 'success' | 'error' | 'info' | 'warning' = 'success') => {
        notify[severity](message);
    }, [notify]);
    const { bots, load } = useBotList({ notify: show });
    useEffect(() => { void load(); }, [load]);
    return (
        <BotConfigDialog
            open={bots.some(b => b.uuid === uuid)}
            mode="edit"
            editUuid={uuid}
            platformId={platform}
            bots={bots}
            onClose={onClose}
            onSaved={async () => { await load(); onSaved(); }}
            notify={show}
        />
    );
}

function RemoteEditor({ hostId, onClose, onSaved }: EditorProps & { hostId: string }) {
    const [host, setHost] = useState<RemoteHostStatus | null>(null);
    useEffect(() => {
        let live = true;
        remoteHostsApi.list().then(r => { if (live) setHost(r.hosts.find(h => h.id === hostId) ?? null); }).catch(() => onClose());
        return () => { live = false; };
    }, [hostId, onClose]);
    if (!host) return null;
    return <RemoteHostDialog open host={host} onClose={onClose} onSaved={() => { onSaved(); onClose(); }} />;
}

export function CredentialEditor({ target, onClose, onSaved }: EditorProps & { target: EditTarget | null }) {
    if (!target) return null;
    switch (target.kind) {
        case 'webtool':
            return <WebToolEditor onClose={onClose} onSaved={onSaved} />;
        case 'mcp':
            return <MCPEditor sourceId={target.sourceId} onClose={onClose} onSaved={onSaved} />;
        case 'bot':
            return <BotEditor uuid={target.uuid} platform={target.platform} onClose={onClose} onSaved={onSaved} />;
        case 'remote':
            return <RemoteEditor hostId={target.hostId} onClose={onClose} onSaved={onSaved} />;
    }
}

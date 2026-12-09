// PROTOTYPE switch (mock mode only, temporary): which bot-page table to show.
// 'current' = today's chats table + Access/Remote dialogs; 'a' = access folded
// into the table with row expansion; 'b' = the same with a side panel. See
// .design/bots-access-table.md. Remove together with ./BotAccessTableProto.
import { ToggleButton, ToggleButtonGroup, Typography, Box } from '@mui/material';
import { useCallback, useState } from 'react';
import i18n from '@/i18n';

export type BotsProto = 'current' | 'a' | 'b';
const KEY = 'tb.botsTableProto';
export const protoEnabled = import.meta.env.MODE === 'mock';

/** zh/en text for the prototype only (not shipped, so not in the locale files). */
export const L = (zh: string, en: string) => (i18n.language?.startsWith('zh') ? zh : en);

function initial(): BotsProto {
    if (!protoEnabled) return 'current';
    const q = new URLSearchParams(window.location.search).get('botsTable');
    const v = q ?? localStorage.getItem(KEY);
    return v === 'a' || v === 'b' ? v : 'current';
}

export function useBotsProto(): [BotsProto, (v: BotsProto) => void] {
    const [v, setV] = useState<BotsProto>(initial);
    const set = useCallback((next: BotsProto) => {
        localStorage.setItem(KEY, next);
        setV(next);
    }, []);
    return [v, set];
}

export function BotsProtoSwitch({ value, onChange }: { value: BotsProto; onChange: (v: BotsProto) => void }) {
    if (!protoEnabled) return null;
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, p: 1, border: 1, borderStyle: 'dashed', borderColor: 'divider' }}>
            <Typography variant="caption" color="text.secondary">{L('原型（仅 mock）', 'Prototype (mock only)')}</Typography>
            <ToggleButtonGroup size="small" exclusive value={value} onChange={(_, v: BotsProto | null) => v && onChange(v)}
                sx={{ '& .MuiToggleButton-root': { textTransform: 'none', py: 0.25 } }}>
                <ToggleButton value="current">{L('现状', 'Current')}</ToggleButton>
                <ToggleButton value="a">{L('A 行内展开', 'A Row expansion')}</ToggleButton>
                <ToggleButton value="b">{L('B 侧边面板', 'B Side panel')}</ToggleButton>
            </ToggleButtonGroup>
        </Box>
    );
}

// TEMPORARY: picks a Workspace home prototype in mock mode (.design/workspace-onboarding.md §5).
// Kept apart from the prototypes so the real page only pulls this switch.
import { Box, ButtonBase } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

export type HomeProto = 'a' | 'b' | 'c' | 'd1' | 'd2';
const ALL: HomeProto[] = ['d1', 'd2', 'a', 'b', 'c'];

const KEY = 'tb.proto.home';
const MOCK = import.meta.env.VITE_USE_MOCK === 'true';

/** Which prototype to show; null = the current page. Only ever set in mock mode. */
export function readHomeProto(): HomeProto | null {
    if (!MOCK) return null;
    const q = new URLSearchParams(window.location.search).get('homeProto');
    if (q) localStorage.setItem(KEY, q);
    const v = q ?? localStorage.getItem(KEY);
    return ALL.includes(v as HomeProto) ? (v as HomeProto) : null;
}


/** The dashed dev-only switch, bottom right (mock mode). */
export function HomeProtoSwitch({ value }: { value: HomeProto | null }) {
    if (!MOCK) return null;
    const pick = (v: string) => {
        localStorage.setItem(KEY, v);
        const u = new URL(window.location.href);
        u.searchParams.delete('homeProto');
        window.location.assign(u.toString());
    };
    return (
        <Box sx={{ position: 'fixed', right: 12, bottom: 12, zIndex: 1300, display: 'flex', gap: 0.5, alignItems: 'center', px: 1, py: 0.5, border: 1, borderStyle: 'dashed', borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', fontSize: fontSizes.micro, color: 'text.secondary' }}>
            proto
            {(['off', ...ALL] as const).map((v) => (
                <ButtonBase key={v} onClick={() => pick(v)} sx={{ px: 0.75, borderRadius: radius.row, fontSize: fontSizes.micro, fontWeight: (value ?? 'off') === v ? 600 : 400, color: (value ?? 'off') === v ? 'primary.main' : 'text.secondary' }}>{v === 'off' ? 'now' : v.toUpperCase()}</ButtonBase>
            ))}
        </Box>
    );
}


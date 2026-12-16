import { Box } from '@mui/material';
import { keyframes, type Theme } from '@mui/material/styles';
import { stateColor } from './project/threadStatus';

/** A slow breath for the running dot: present, never blinking. */
const breathe = keyframes`0%, 100% { opacity: 1; } 50% { opacity: 0.45; }`;

export interface StatusDotsProps {
    /** Work runs here: the neutral dot, in the outer column. */
    running?: boolean;
    /** Something waits on the user: the coloured dot, in the inner column. `failed` reads red. */
    attention?: boolean | 'failed';
    /** Dot diameter in px. */
    size?: number;
    /** Hover text: what the shown dots mean. */
    title?: string;
    className?: string;
}

/**
 * A row's status, as up to two dots in fixed columns: running (neutral, the
 * row's own text colour, breathing slowly) then waiting on you (amber, or red
 * when failed). Both show when both hold, so a row that waits on the user still
 * tells whether something runs there. The slot is always as wide as two dots, so
 * the icon and name after it never move as dots come and go
 * (`.design/projects-visual.md`, "Sidebar status dots"). Decorative: the row
 * says the same in words (aria-describedby / title).
 */
export function StatusDots({ running, attention, size = 6, title, className }: StatusDotsProps) {
    const gap = Math.round(size / 3);
    const state = running && attention ? 'both' : attention ? 'attention' : running ? 'running' : 'idle';
    const dot = { width: size, height: size, borderRadius: '50%', flexShrink: 0 } as const;
    return (
        <Box
            component="span"
            className={className}
            aria-hidden
            title={title}
            data-state={state}
            sx={{ display: 'inline-flex', alignItems: 'center', gap: `${gap}px`, flexShrink: 0, width: size * 2 + gap }}
        >
            <Box
                component="span"
                className="status-dot-running"
                sx={{
                    ...dot,
                    bgcolor: 'currentColor',
                    opacity: running ? 1 : 0,
                    ...(running && {
                        animation: `${breathe} 2.4s ease-in-out infinite`,
                        '@media (prefers-reduced-motion: reduce)': { animation: 'none' },
                    }),
                }}
            />
            <Box
                component="span"
                className="status-dot-attention"
                sx={(theme: Theme) => ({
                    ...dot,
                    bgcolor: attention === 'failed' ? stateColor('failed')(theme) : theme.palette.warning.main,
                    opacity: attention ? 1 : 0,
                })}
            />
        </Box>
    );
}

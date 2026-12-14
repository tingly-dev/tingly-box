import { SvgIcon, type SvgIconProps } from '@mui/material';
import { IconPresentation } from '@tabler/icons-react';
import { BarChart, Movie, Palette, TextSnippet, tablerMui } from '@/components/icons';
import type { Kind } from './projects';

function CanvasEasel(props: SvgIconProps) {
    return <SvgIcon {...props} className="canvas-easel">
        <g fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round">
            <rect x="4" y="5" width="16" height="11" rx="1" />
            <path d="M12 2v3M3 16h18M9 16l-3 6m9-6 3 6" />
        </g>
    </SvgIcon>;
}

const icons = {
    design: CanvasEasel, slides: tablerMui(IconPresentation),
    'design-system': Palette, dashboard: BarChart, docs: TextSnippet, motion: Movie,
};

export function ProjectIcon({ kind, size = 18 }: { kind: Kind; size?: number }) {
    const Icon = icons[kind] ?? icons.design;
    return <Icon sx={{ fontSize: size }} />;
}

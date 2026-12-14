import { IconArtboard, IconPresentation, IconLayoutDashboard } from '@tabler/icons-react';
import { Article, Movie, Palette, tablerMui } from '@/components/icons';
import type { Kind } from './projects';

const icons = {
    design: tablerMui(IconArtboard), slides: tablerMui(IconPresentation),
    'design-system': Palette, dashboard: tablerMui(IconLayoutDashboard), docs: Article, motion: Movie,
};

export function ProjectIcon({ kind, size = 18 }: { kind: Kind; size?: number }) {
    const Icon = icons[kind] ?? icons.design;
    return <Icon sx={{ fontSize: size }} />;
}

import type { SxProps } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { LocationOn as LocationOnIcon } from '@/components/icons';
import { EMPTY_SX } from '@/constants/defaults';
import type { ChipTone } from '@tingly/ui/theme/chip';

interface RegionBadgeProps {
  region: 'cn' | 'global' | 'self-hosted';
  size?: 'small' | 'medium';
  sx?: SxProps;
}

const regionTone: Record<RegionBadgeProps['region'], ChipTone> = { cn: 'error', 'self-hosted': 'warning', global: 'primary' };

const RegionBadge: React.FC<RegionBadgeProps> = ({ region, size = 'small', sx = EMPTY_SX }) => (
  <Tag
    tone={regionTone[region]}
    size={size === 'small' ? 'sm' : 'md'}
    icon={<LocationOnIcon />}
    label={region === 'cn' ? 'CN' : region === 'self-hosted' ? 'Self-hosted' : 'Global'}
    sx={sx}
  />
);

export default RegionBadge;

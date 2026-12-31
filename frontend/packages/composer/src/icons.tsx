import { IconArrowUp, IconPaperclip, IconPlayerStopFilled, IconPlus } from '@tabler/icons-react';
import { tablerMui, tablerMuiFilled } from '@tingly/ui/icons';

// The composer's icons. Most come from @tingly/ui; these four are drawn the
// way Projects drew them before the composer had its own package.
export { ChevronRight, Close, Description, ExpandMore, Settings } from '@tingly/ui/icons';
export const ArrowUpward = tablerMui(IconArrowUp);
export const Stop = tablerMuiFilled(IconPlayerStopFilled);
export const Attach = tablerMui(IconPaperclip);
export const Add = tablerMui(IconPlus);

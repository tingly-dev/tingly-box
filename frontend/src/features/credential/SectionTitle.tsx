import { Stack, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import type { SxProps, Theme } from '@mui/material';
import { tableTitleSx } from '@tingly/ui/theme/table';

/** A Credentials section heading with its row count (AI keys, System, Tools): the same
 *  14px / 600 title a table card's header bar uses (`.design/table-tokens.md`). */
export const SectionTitle = ({ label, count, sx }: { label: string; count: number; sx?: SxProps<Theme> }) => (
    <Stack direction="row" spacing={1} sx={{ alignItems: "center", ...sx }}>
        <Typography variant="subtitle1" sx={tableTitleSx}>{label}</Typography>
        <Tag label={count} tone="primary" look="outline" sx={{ minWidth: 20 }} />
    </Stack>
);

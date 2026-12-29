import { Chip, Stack, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { tableTitleSx } from '@tingly/ui/theme/table';

/** A Credentials section heading with its row count (AI keys, System, Tools): the same
 *  14px / 600 title a table card's header bar uses (`.design/table-tokens.md`). */
export const SectionTitle = ({ label, count, sx }: { label: string; count: number; sx?: SxProps<Theme> }) => (
    <Stack direction="row" spacing={1} sx={{ alignItems: "center", ...sx }}>
        <Typography variant="subtitle1" sx={tableTitleSx}>{label}</Typography>
        <Chip label={count} size="small" color="primary" variant="outlined" sx={{ height: 20, minWidth: 20, fontSize: fontSizes.micro }}/>
    </Stack>
);

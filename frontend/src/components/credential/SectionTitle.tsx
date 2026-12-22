import { Chip, Stack, Typography } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';

/** A Credentials section heading with its row count (AI keys, System, Tools). */
export const SectionTitle = ({ label, count }: { label: string; count: number }) => (
    <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 1.5 }}>
        <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>{label}</Typography>
        <Chip label={count} size="small" color="primary" variant="outlined" sx={{ height: 20, minWidth: 20, fontSize: fontSizes.micro }}/>
    </Stack>
);

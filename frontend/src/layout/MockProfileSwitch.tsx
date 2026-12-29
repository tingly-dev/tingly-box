import { useState } from 'react';
import { Box, ListItemButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { Check, Person, Users } from '@/components/icons';
import { resolveMockDataProfile, switchMockDataProfile, type MockDataProfile } from '@/mocks/mockConfig';
import { activityItemSx, railInteractionSx } from './styles';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { menuOpenSx } from '@tingly/ui/theme/states';

// Dev-only (`pnpm dev:mock`): which data the mock backend has, a new user's
// fresh install or a general user's full set (mocks/mockConfig.ts). ActivityBar
// loads it lazily, only when import.meta.env.DEV and mock mode are on, so
// production builds drop it. Not translated: it is a developer tool, like the
// probe's simulate buttons.
const PROFILES: Record<MockDataProfile, { label: string; short: string; detail: string; Icon: typeof Person }> = {
    newcomer: { label: 'New user', short: 'New', detail: 'Fresh install, no data yet', Icon: Person },
    populated: { label: 'General user', short: 'General', detail: 'Used for a while, lots of config', Icon: Users },
};

export function MockProfileSwitch() {
    const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
    const current = resolveMockDataProfile();
    const { label, short, Icon } = PROFILES[current];
    const title = `Mock data: ${label} (dev only)`;

    return (
        // Stretch the native button to the rail width, like QuotaMenu above.
        <Box sx={{ display: 'flex', flexDirection: 'column' }}>
            <Tooltip title={title} placement="right" arrow>
                <ListItemButton
                    component="button"
                    type="button"
                    aria-label={title}
                    aria-haspopup="menu"
                    aria-expanded={Boolean(anchorEl)}
                    onClick={event => setAnchorEl(event.currentTarget)}
                    // Looks like the rail items around it; the tooltip and the
                    // menu say it is a dev control.
                    sx={activityItemSx({
                        ...railInteractionSx,
                        ...(anchorEl && menuOpenSx),
                    })}
                >
                    <ListItemIcon sx={{ minWidth: 0, color: 'inherit', justifyContent: 'center' }}>
                        <Icon sx={{ fontSize: iconSize.lg }} />
                    </ListItemIcon>
                    <Typography variant="caption" sx={{ color: 'inherit', textAlign: 'center', lineHeight: 1.2 }}>
                        {short}
                    </Typography>
                </ListItemButton>
            </Tooltip>
            <Menu
                open={Boolean(anchorEl)}
                anchorEl={anchorEl}
                onClose={() => setAnchorEl(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                slotProps={{ paper: { sx: { ml: 0.5, minWidth: 260 } } }}
            >
                <Typography variant="overline" color="text.secondary" sx={{ px: 2, display: 'block' }}>
                    Mock data · dev only
                </Typography>
                {(Object.keys(PROFILES) as MockDataProfile[]).map(profile => (
                    <MenuItem
                        key={profile}
                        selected={profile === current}
                        onClick={() => {
                            setAnchorEl(null);
                            if (profile !== current) switchMockDataProfile(profile);
                        }}
                    >
                        <ListItemIcon>{profile === current && <Check fontSize="small" />}</ListItemIcon>
                        <ListItemText primary={PROFILES[profile].label} secondary={PROFILES[profile].detail} />
                    </MenuItem>
                ))}
            </Menu>
        </Box>
    );
}

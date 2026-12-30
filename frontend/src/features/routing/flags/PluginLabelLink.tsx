import { Settings } from '@/components/icons';
import { IconButton, Tooltip } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';

interface PluginLabelLinkProps {
    /** Where the jump goes (e.g. the setting's own page). */
    to: string;
    /** Tooltip / accessible name for the link. */
    label: string;
}

/**
 * A Plugins panel row's optional jump, shown right beside the row label.
 * Shared by every row that opens its setting elsewhere (Web Tool → Server
 * Tools, Claude Code MCP → its profile/Tools page), so they look the same.
 */
export default function PluginLabelLink({ to, label }: PluginLabelLinkProps) {
    const navigate = useNavigate();
    return (
        <Tooltip title={label}>
            <IconButton size="small" aria-label={label} onClick={() => navigate(to)} sx={{ p: iconButtonPadding.inline }}>
                <Settings fontSize="small" />
            </IconButton>
        </Tooltip>
    );
}

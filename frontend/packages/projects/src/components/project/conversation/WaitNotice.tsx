import type { ReactNode } from 'react';
import { Box, Stack } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { ThreadStateMark } from '../threads/threadStatus';

interface Props {
    /** The Worker's status (waiting or failed), for its mark. */
    status: string;
    /** Why it waits on the user. */
    children: ReactNode;
    /** What the user can do about it. */
    actions?: ReactNode;
}

/**
 * Why a Worker waits on the user, and what they can do: a thread's question,
 * failure or interrupted turn, and the coordinator's interrupted message read
 * the same way (.design/worker-loop.md Q5).
 */
export function WaitNotice({ status, children, actions }: Props) {
    return (
        <Box role="status" sx={{ mt: 1, display: 'flex', alignItems: 'flex-start', gap: 1, px: 1.25, py: 0.75, borderRadius: radius.row, bgcolor: 'action.hover', fontSize: fontSizes.md, color: 'text.primary', overflowWrap: 'anywhere' }}>
            <Box sx={{ pt: '3px' }}><ThreadStateMark status={status} /></Box>
            <Box sx={{ flex: 1 }}>{children}</Box>
            {actions && <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>{actions}</Stack>}
        </Box>
    );
}

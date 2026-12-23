import React from 'react';
import { Box, IconButton, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import ConfigRow from '@/components/ConfigRow';
import { ChoiceToggle } from '@/components/ChoiceToggle';
import { ContentCopy as ContentCopyIcon, Terminal as TerminalIcon } from '@/components/icons';
import { copyableTextStyle } from '@/styles/textStyles';
import type { LaunchCommandMode } from '../hooks/useLaunchCommand';
import { useLaunchCommand } from '../hooks/useLaunchCommand';

/** Copy + npx / global switch for a launch command row. */
export const LaunchCommandActions: React.FC<{
    command: string;
    mode: LaunchCommandMode;
    onModeChange: (mode: LaunchCommandMode) => void;
    onCopy: (text: string, label: string) => void;
}> = ({ command, mode, onModeChange, onCopy }) => {
    const { t } = useTranslation();
    return (
        <>
            <Tooltip title={t('claudeCode.profile.copyCommand')} arrow>
                <IconButton size="small" aria-label={t('claudeCode.profile.copyCommand')} onClick={() => onCopy(command, 'command')}>
                    <ContentCopyIcon fontSize="small" />
                </IconButton>
            </Tooltip>
            <ChoiceToggle
                value={mode}
                onChange={onModeChange}
                options={[
                    {
                        value: 'npx', label: 'NPX', tooltip: 'Use npx command',
                        // The same green "n" disc the old icon-only switch used for npx.
                        icon: (
                            <Box component="span" sx={{ width: 16, height: 16, borderRadius: '50%', bgcolor: 'success.main', color: 'background.paper', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', fontSize: 11, fontWeight: 600, lineHeight: 1 }}>
                                n
                            </Box>
                        ),
                    },
                    { value: 'global', label: t('claudeCode.profile.commandGlobal'), tooltip: 'Use global CLI command', icon: <TerminalIcon /> },
                ]}
            />
        </>
    );
};

/**
 * The "Start" row of the default Claude Code config: the terminal command
 * that launches Claude Code with these settings, `tingly-box profile default`
 * (profiles show `profile <name>` on their own page).
 */
const ClaudeCodeLaunchCommandRow: React.FC<{ onCopy: (text: string, label: string) => void }> = ({ onCopy }) => {
    const { t } = useTranslation();
    const { mode, setMode, build } = useLaunchCommand();
    const command = build('default');
    return (
        <Box sx={{ px: 2, pt: 1 }}>
            <ConfigRow
                activeTab="start"
                onTabChange={() => undefined}
                tabs={[{
                    key: 'start',
                    label: t('claudeCode.profile.quickStart'),
                    content: (
                        <Tooltip title={t('claudeCode.defaultLaunchHint')} arrow>
                            <Typography variant="subtitle2" onClick={() => onCopy(command, 'command')} sx={copyableTextStyle}>
                                {command}
                            </Typography>
                        </Tooltip>
                    ),
                    actions: <LaunchCommandActions command={command} mode={mode} onModeChange={setMode} onCopy={onCopy} />,
                }]}
            />
        </Box>
    );
};

export default ClaudeCodeLaunchCommandRow;

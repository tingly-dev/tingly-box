import { memo, type ReactNode } from 'react';
import { Box, Divider, IconButton, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Add, Attach, Settings } from './icons';
import { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { fontWeights } from '@tingly/ui/theme/text';
import { composerTokens } from './tokens';

/**
 * A command in the slash menu and the + menu. Every text is the host's,
 * already translated: the composer only lays the row out.
 */
export interface SlashCommand {
    name: string;
    /** The argument hint after the name ("optional instructions"), or none. */
    hint?: string;
    description: string;
    /** The prompt a loaded command expands to, shown on hover. */
    prompt?: string;
    /** The left column ("skill"); a command with a kind also names itself in its tooltip. Built-ins leave it out. */
    kind?: string;
    /** The right column: where the command comes from ("project"). */
    source?: string;
    /** The tooltip's sentence about where it comes from. */
    sourceTip?: string;
}

/** Width of the left (kind) and right (source) columns of a command row, so
 * names and sources line up on every row. */
export const KIND_COL = '44px';
export const SOURCE_COL = '56px';
const PLUS_MAX_HEIGHT = 'min(24rem, 60vh)';
const PLUS_MAX_WIDTH = 'calc(100vw - 32px)';

/** A row's hover text: its source, then the description, then the prompt. */
export const commandTip = (c: SlashCommand): string => [c.sourceTip, c.description, c.prompt !== c.description && c.prompt]
    .filter(Boolean).join('\n\n');

/**
 * The one "+" every composer shows. It always opens the same menu
 * (ComposerPlusMenu) with whatever the host offers; with nothing usable in
 * it (files are blocked and there are no commands) it is disabled and its
 * tooltip says why. Memoized: typing re-renders the Composer on every key.
 */
export const ComposerPlusButton = memo(function ComposerPlusButton({ disabled, blockedReason, open, onOpen, fileInput }: {
    disabled: boolean;
    /** Shown as the tooltip while the button is disabled for this reason. */
    blockedReason?: string;
    open: boolean;
    onOpen: (anchor: HTMLElement) => void;
    /** The hidden file input the menu's "Attach files" clicks (rendered by the caller, kept stable for memo). */
    fileInput?: ReactNode;
}) {
    const { t } = useTranslation('composer');
    return (
        <ControlTooltip title={blockedReason || t('add')} suppressed={open}>
            <span>
                <IconButton
                    size="small"
                    disabled={disabled}
                    onClick={(e) => onOpen(e.currentTarget)}
                    aria-label={t('add')}
                    aria-haspopup="menu"
                    aria-expanded={open || undefined}
                    data-testid="composer-plus"
                    className="composer-plus"
                    sx={{ color: 'text.secondary' }}
                >
                    <Add fontSize="small" />
                </IconButton>
                {fileInput}
            </span>
        </ControlTooltip>
    );
});

/**
 * The + menu: the commands first (picking one inserts "/name " into the
 * box), then a fixed bottom area with the actions that are not commands —
 * attaching files and managing the commands. Each part shows only when the
 * host offers it, so every composer shares one menu with its own items.
 */
export function ComposerPlusMenu({ anchor, onClose, commands, onPickCommand, attach, manageCommands }: {
    anchor: HTMLElement | null;
    onClose: () => void;
    commands: SlashCommand[];
    onPickCommand: (name: string) => void;
    /** Files can attach; `blocked` disables the item and says why; `hint` is its hover text. */
    attach?: { blocked?: string; hint?: string; disabled: boolean; onPick: () => void };
    /** An item under the commands that opens the host's command editor. */
    manageCommands?: { label: string; onClick: () => void };
}) {
    const { t } = useTranslation('composer');
    const pick = (run: () => void) => { onClose(); run(); };
    return (
        <Menu
            anchorEl={anchor}
            open={!!anchor}
            onClose={onClose}
            anchorOrigin={{ vertical: 'top', horizontal: 'left' }}
            transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
            // Never wider than the screen: on a phone the rows shrink (descriptions cut first) instead of running off its edge.
            slotProps={{ paper: { sx: { minWidth: `min(${commands.length > 0 ? 320 : 200}px, ${PLUS_MAX_WIDTH})`, maxWidth: `min(460px, ${PLUS_MAX_WIDTH})`, maxHeight: PLUS_MAX_HEIGHT } } }}
        >
            {commands.map((c) => (
                <Tooltip
                    key={c.name}
                    placement="right"
                    enterDelay={400}
                    title={(
                        <Box component="span" sx={{ display: 'block', whiteSpace: 'pre-wrap', fontSize: fontSizes.sm }}>
                            {c.kind && <Box component="span" sx={{ display: 'block', fontFamily: fontMono, fontWeight: fontWeights.semibold, mb: 0.5 }}>/{c.name}</Box>}
                            {c.sourceTip && <Box component="span" sx={{ display: 'block', opacity: 0.8, mb: 0.5, fontFamily: 'inherit' }}>{c.sourceTip}</Box>}
                            {c.description}
                            {c.prompt && c.prompt !== c.description && <Box component="span" sx={{ display: 'block', mt: 0.5, fontFamily: fontMono }}>{c.prompt}</Box>}
                        </Box>
                    )}
                >
                    <MenuItem onClick={() => pick(() => onPickCommand(c.name))} sx={{ gap: 1, minWidth: 0 }}>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${KIND_COL}` }}>{c.kind}</Typography>
                        <Box component="span" sx={{ fontFamily: fontMono, fontWeight: fontWeights.semibold, fontSize: fontSizes.base, flexShrink: 0.3, maxWidth: composerTokens.commandName, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>/{c.name}</Box>
                        {c.hint && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ flexShrink: 2, minWidth: 0 }}>{c.hint}</Typography>}
                        <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ ml: 'auto', pl: 2, textAlign: 'right', maxWidth: 220, flex: '1 1 0', minWidth: 0 }}>{c.description}</Typography>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${SOURCE_COL}`, textAlign: 'right' }}>{c.source}</Typography>
                    </MenuItem>
                </Tooltip>
            ))}
            {/* The bottom action area: commands are the list's content, the
                actions that are not one of them stay fixed below it, so the
                first row is always a command whether or not files can attach. */}
            {commands.length > 0 && (attach || manageCommands) && <Divider sx={{ my: 0.5 }} />}
            {attach && (
                <MenuItem
                    disabled={attach.disabled}
                    title={attach.blocked || attach.hint || t('attach')}
                    onClick={() => pick(attach.onPick)}
                    sx={{ gap: 1 }}
                >
                    <Attach fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{t('attach')}</Box>
                    {/* A disabled item shows no hover title: say why in the row. */}
                    {attach.blocked && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ ml: 'auto', pl: 2, minWidth: 0 }}>{attach.blocked}</Typography>}
                </MenuItem>
            )}
            {manageCommands && (
                <MenuItem onClick={() => pick(manageCommands.onClick)} sx={{ gap: 1 }}>
                    <Settings fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{manageCommands.label}</Box>
                </MenuItem>
            )}
        </Menu>
    );
}

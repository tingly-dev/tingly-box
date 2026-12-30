import { memo } from 'react';
import { Box, Divider, IconButton, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Add, Attach, Settings } from './icons';
import { ControlTooltip } from './ControlTooltip';
import { uploadLimitLabel } from '../utils/uploadLimit';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatPicker } from '../transcript/chatTokens';

/** A command in the slash menu and the + menu. Built-ins carry i18n keys; a custom command's
 * description is the user's own text. */
export interface SlashCommand {
    name: string;
    /** i18n key for the argument hint, or '' */
    hint: string;
    /** i18n key, or the user's description when literal */
    description: string;
    literal?: boolean;
    /** The prompt a custom command expands to, shown on hover. */
    prompt?: string;
    /** Where a loaded skill lives: project, repo, user (home) or global (config.json). */
    scope?: string;
}

/** Width of the left (kind) and right (source) columns of a command row, so
 * names and sources line up on every row. */
export const KIND_COL = '44px';
export const SOURCE_COL = '56px';
const PLUS_MAX_HEIGHT = 'min(24rem, 60vh)';
const PLUS_MAX_WIDTH = 'calc(100vw - 32px)';

/** The left column: blank for a built-in, "skill" for anything loaded. */
export const kindKey = (c: SlashCommand): string => (c.literal ? 'composer.tag.skill' : '');
/** Home and config.json skills are "global"; everything nearer is "project". */
const isGlobalScope = (scope?: string): boolean => scope === 'user' || scope === 'global';
/** The right column: the source of a loaded skill, blank for a built-in. */
export const sourceKey = (c: SlashCommand): string => (c.literal ? (isGlobalScope(c.scope) ? 'composer.tag.from.global' : 'composer.tag.from.project') : '');
/** The tooltip's source sentence. */
export const sourceTipKey = (c: SlashCommand): string => (c.literal ? (isGlobalScope(c.scope) ? 'composer.tag.tip.global' : 'composer.tag.tip.project') : '');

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
    fileInput?: React.ReactNode;
}) {
    const { t } = useTranslation('projects');
    return (
        <ControlTooltip title={blockedReason || t('composer.add')} suppressed={open}>
            <span>
                <IconButton
                    size="small"
                    disabled={disabled}
                    onClick={(e) => onOpen(e.currentTarget)}
                    aria-label={t('composer.add')}
                    aria-haspopup="menu"
                    aria-expanded={open || undefined}
                    data-testid="composer-plus"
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
 * attaching files and managing skills. Each part shows only when the host
 * offers it, so every composer shares one menu with its own items.
 */
export function ComposerPlusMenu({ anchor, onClose, commands, onPickCommand, attach, onManageCommands }: {
    anchor: HTMLElement | null;
    onClose: () => void;
    commands: SlashCommand[];
    onPickCommand: (name: string) => void;
    /** Files can attach; `blocked` disables the item and says why. */
    attach?: { blocked?: string; disabled: boolean; onPick: () => void };
    onManageCommands?: () => void;
}) {
    const { t } = useTranslation('projects');
    const description = (c: SlashCommand) => (c.literal ? c.description : t(c.description));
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
                            {c.literal && <Box component="span" sx={{ display: 'block', fontFamily: fontMono, fontWeight: fontWeights.semibold, mb: 0.5 }}>/{c.name}</Box>}
                            {sourceTipKey(c) && <Box component="span" sx={{ display: 'block', opacity: 0.8, mb: 0.5, fontFamily: 'inherit' }}>{t(sourceTipKey(c))}</Box>}
                            {description(c)}
                            {c.prompt && c.prompt !== description(c) && <Box component="span" sx={{ display: 'block', mt: 0.5, fontFamily: fontMono }}>{c.prompt}</Box>}
                        </Box>
                    )}
                >
                    <MenuItem onClick={() => pick(() => onPickCommand(c.name))} sx={{ gap: 1, minWidth: 0 }}>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${KIND_COL}` }}>{kindKey(c) && t(kindKey(c))}</Typography>
                        <Box component="span" sx={{ fontFamily: fontMono, fontWeight: fontWeights.semibold, fontSize: fontSizes.base, flexShrink: 0.3, maxWidth: chatPicker.commandName, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>/{c.name}</Box>
                        {c.hint && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ flexShrink: 2, minWidth: 0 }}>{t(c.hint)}</Typography>}
                        <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ ml: 'auto', pl: 2, textAlign: 'right', maxWidth: 220, flex: '1 1 0', minWidth: 0 }}>{description(c)}</Typography>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${SOURCE_COL}`, textAlign: 'right' }}>{sourceKey(c) && t(sourceKey(c))}</Typography>
                    </MenuItem>
                </Tooltip>
            ))}
            {/* The bottom action area: commands are the list's content, the
                actions that are not one of them stay fixed below it, so the
                first row is always a command whether or not files can attach. */}
            {commands.length > 0 && (attach || onManageCommands) && <Divider sx={{ my: 0.5 }} />}
            {attach && (
                <MenuItem
                    disabled={attach.disabled}
                    title={attach.blocked || t('composer.attachHint', { limit: uploadLimitLabel() })}
                    onClick={() => pick(attach.onPick)}
                    sx={{ gap: 1 }}
                >
                    <Attach fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{t('composer.attach')}</Box>
                    {/* A disabled item shows no hover title: say why in the row. */}
                    {attach.blocked && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ ml: 'auto', pl: 2, minWidth: 0 }}>{attach.blocked}</Typography>}
                </MenuItem>
            )}
            {onManageCommands && (
                <MenuItem onClick={() => pick(onManageCommands)} sx={{ gap: 1 }}>
                    <Settings fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{t('project.commands.manage')}</Box>
                </MenuItem>
            )}
        </Menu>
    );
}

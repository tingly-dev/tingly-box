import { memo, useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, CircularProgress, Divider, IconButton, InputBase, ListItemText, Menu, MenuItem, Paper, Tooltip, Typography, useMediaQuery, useTheme } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Attachment } from '../client';
import { isLongText, lineCount, pastedTextFile } from './attachments';
import { DisclosureChevron } from './common/Disclosure';
import { Add, ArrowUpward, Attach, Close, Description, ExpandMore, Settings, Stop } from './icons';
import { ControlTooltip } from './ControlTooltip';
import { ModelPicker } from './ModelPicker';
import { EffortPicker } from './EffortPicker';
import type { ModelSource } from '../hooks/useModels';
import { formatBytes } from '../utils/format';
import { precheckUploads, uploadLimitLabel } from '../utils/uploadLimit';
import { radius } from '@tingly/ui/theme/radius';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { elevation } from '@tingly/ui/theme/elevation';
import { useInputHistory, type HistoryItem } from '@tingly/ui/hooks/useInputHistory';

/** A command in the slash menu. Built-ins carry i18n keys; a custom command's
 * description is the user's own text. */
interface SlashCommand {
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
const KIND_COL = '44px';
const SOURCE_COL = '56px';
/** The command lists show about eight rows, less when the window is short,
 * and scroll inside; a row's description is one line, the full text on hover. */
const SLASH_MAX_HEIGHT = 'min(18rem, 40vh)';
const PLUS_MAX_HEIGHT = 'min(24rem, 60vh)';

/** The left column: blank for a built-in, "skill" for anything loaded. */
const kindKey = (c: SlashCommand): string => (c.literal ? 'composer.tag.skill' : '');
/** Home and config.json skills are "global"; everything nearer is "project". */
const isGlobalScope = (scope?: string): boolean => scope === 'user' || scope === 'global';
/** The right column: the source of a loaded skill, blank for a built-in. */
const sourceKey = (c: SlashCommand): string => (c.literal ? (isGlobalScope(c.scope) ? 'composer.tag.from.global' : 'composer.tag.from.project') : '');
/** The tooltip's source sentence. */
const sourceTipKey = (c: SlashCommand): string => (c.literal ? (isGlobalScope(c.scope) ? 'composer.tag.tip.global' : 'composer.tag.tip.project') : '');

/** The commands the slash menu offers; the host runs them (Projects intercepts the text). */
const SLASH_COMMANDS: SlashCommand[] = [
    { name: 'compact', hint: 'composer.compactHint', description: 'composer.compactDescription' },
    { name: 'btw', hint: '', description: 'composer.btwDescription' },
    { name: 'clear', hint: '', description: 'composer.clearDescription' },
];

/** A /btw command: only the whole message counts, and the name is case-insensitive. */
const BTW_RE = /^\/btw(?:\s+([\s\S]*))?$/i;

/** What a side question answers. */
export interface BtwAnswer {
    answer: string;
    /** Set when the agent could not answer directly (it tried to call a tool, say). */
    synthetic?: boolean;
}

/** A file on its way into the message: uploading, ready, or refused. */
interface Pending {
    key: number;
    name: string;
    /** Lines of a long paste stored as a file; the chip says so instead of a file name. */
    lines?: number;
    /** Local preview of an image while and after it uploads. */
    preview?: string;
    done?: Attachment;
}

/**
 * How a message meets a running turn. "insert" (the default, sent with no
 * mode) puts it into the turn: the model reads it at its next step, after the
 * running tool call. "next_turn" holds it until the turn ends. Stopping a
 * turn is the Stop button, not a way of sending.
 */
export type SendMode = 'insert' | 'next_turn';

export interface ComposerProps {
    /**
     * Returns false to keep the text in the box (e.g. the send failed). The
     * mode is only passed when the user chose one from the send menu.
     */
    onSend: (text: string, attachments: Attachment[], mode?: SendMode) => Promise<boolean | void> | boolean | void;
    /**
     * Stores files for the message and returns what to send with it. Setting
     * it turns on the attach button, dropping files and pasting (a long
     * paste becomes a text file).
     */
    attach?: (files: File[]) => Promise<Attachment[]>;
    /** Why attaching is unavailable right now; shows the button disabled with this hint, and ignores paste and drop of files. */
    attachBlocked?: string;
    /** Reports whether the draft contains pending or uploaded files. */
    onAttachmentsChange?: (hasAttachments: boolean) => void;
    /** A turn runs: Stop shows when onStop is set, and Send waits unless sendWhileStreaming. */
    streaming?: boolean;
    onStop?: () => void | Promise<void>;
    /** Send stays available while a turn runs (the host adds it to the turn, or queues it). */
    sendWhileStreaming?: boolean;
    /**
     * While a turn runs, the send button gets a menu to choose between
     * inserting into the turn and sending after it (Alt+Enter is "next
     * turn"). The host must honour the mode passed to onSend.
     */
    sendModes?: boolean;
    /**
     * False when the running turn cannot take a message mid-turn (its agent
     * reads input only between turns): Enter then sends for the next turn and
     * the menu says why Insert is off. Default true.
     */
    insertable?: boolean;
    disabled?: boolean;
    /** False holds Send while the text can still be edited (e.g. no folder picked yet). */
    canSubmit?: boolean;
    placeholder?: string;
    autoFocus?: boolean;
    /** Shows the model picker when onModelChange is set. */
    model?: string;
    onModelChange?: (m: string) => void;
    /** What `model` is for, when other model pickers share the box. */
    modelLabel?: string;
    /** Shows the effort picker beside the model picker when onEffortChange is set. */
    effort?: string;
    onEffortChange?: (effort: string) => void;
    /** What `effort` is for, when other effort pickers share the box. */
    effortLabel?: string;
    /** Projects use their host's models; standalone Chats use their saved connection. */
    modelSource?: ModelSource;
    /** Controls above the text (a host's profile, model and permission pickers). */
    context?: ReactNode;
    /** Fold secondary configuration out of the conversation until requested. */
    contextCollapsible?: boolean;
    /** Label for the optional context disclosure. */
    contextLabel?: string;
    /** Controls shown at the bottom-left (project / memory chips). */
    leftSlot?: ReactNode;
    /** A whole row between the text and the action row: the model identity and its status ring. */
    modelSlot?: ReactNode;
    /** One row: attach, leftSlot, the input and send/stop (the phone's composer). */
    inlineRow?: boolean;
    /** Tighter spacing and bottom-aligned actions for a row with several pickers. */
    compactToolbar?: boolean;
    /** Lines the box shows when empty (one by default). */
    minRows?: number;
    /** Text to place in the box when it changes (e.g. a refused first message). */
    seed?: string;
    /**
     * Keep the text in the box until onSend accepts it, instead of clearing
     * it at once. For a send that is a quick request (a page reload while it
     * is in flight keeps the text); a streamed reply clears at once instead.
     */
    keepUntilSent?: boolean;
    /** Controlled text, for hosts that keep drafts; uncontrolled otherwise. */
    text?: string;
    onTextChange?: (text: string) => void;
    /** Called with what was sent once it was accepted, instead of clearing the box (a host clears its own draft). */
    onAccepted?: (sent: string) => void;
    /** Show the send keys under the box (desktop only). */
    keysHint?: boolean;
    /** Typing "/" at the start offers the slash commands the host runs. */
    slashCommands?: boolean;
    /**
     * Skills to offer beside the built-ins, from GET /threads/{id}/commands.
     * They come from the project's .agents/skills (Agent Skills), with Claude
     * Code's files and config.json as read-compatible fallbacks. Selecting one
     * inserts "/name "; the host expands it to its instructions.
     */
    commands?: Array<{ name: string; description: string; arguments?: boolean; prompt?: string; source?: string; scope?: string }>;
    /**
     * Opens the project's skill editor from the + menu's bottom area.
     * Without it the menu lists the skills but offers no editing.
     */
    onManageCommands?: () => void;
    /**
     * Answers a "/btw question" beside the conversation. The answer shows in
     * a dismissible card above the box and is never sent as a message; the
     * request is aborted when the card is closed.
     */
    onBtw?: (question: string, signal: AbortSignal) => Promise<BtwAnswer>;
    /**
     * The next prompt the agent predicts the user will type. While the box is
     * empty it shows as ghost text, and Tab (or →) puts it in the box to edit
     * or send; a touch screen gets a chip to tap instead. It is never sent by
     * itself, and it hides while a menu or the /btw card is open, while a turn
     * runs, or once anything is typed.
     */
    suggestion?: string;
    /**
     * The user's earlier messages, newest first, for Up/Down recall (see
     * useInputHistory in @tingly/ui). Give `at` to interleave them with the
     * stored list by time.
     */
    history?: ReadonlyArray<string | HistoryItem>;
    /** localStorage key under which sent messages are kept for recall across reloads. */
    historyKey?: string;
}

/** A callback with a stable identity that always runs the latest closure, so memoized children are not re-rendered by it. */
function useEvent<A extends unknown[], R>(fn: (...args: A) => R): (...args: A) => R {
    const latest = useRef(fn);
    useLayoutEffect(() => { latest.current = fn; });
    return useCallback((...args: A) => latest.current(...args), []);
}

// Typing re-renders the Composer on every key; these buttons carry a
// Tooltip + Popper each and do not depend on the text, so they are memoized
// (the dev-build profile put them at about a third of a keystroke's render).
const FileInput = memo(function FileInput({ onFiles, fileInput }: {
    onFiles: (files: File[]) => void; fileInput: React.RefObject<HTMLInputElement | null>;
}) {
    return (
        <input
            ref={fileInput}
            type="file"
            multiple
            hidden
            data-testid="composer-file-input"
            onChange={(e) => {
                onFiles(Array.from(e.target.files ?? []));
                e.target.value = '';
            }}
        />
    );
});

const AttachButton = memo(function AttachButton({ title, label, disabled, thread, onPick, onFiles, fileInput }: {
    title: string; label: string; disabled: boolean; thread: boolean;
    onPick: () => void; onFiles: (files: File[]) => void; fileInput: React.RefObject<HTMLInputElement | null>;
}) {
    return (
        <ControlTooltip title={title}>
            <span>
                <IconButton size="small" disabled={disabled} onClick={onPick} aria-label={label} sx={{ color: 'text.secondary' }}>
                    {thread ? <Add fontSize="small" /> : <Attach fontSize="small" />}
                </IconButton>
                <FileInput onFiles={onFiles} fileInput={fileInput} />
            </span>
        </ControlTooltip>
    );
});

const SendButton = memo(function SendButton({ title, label, disabled, sending, onClick }: {
    title: string; label: string; disabled: boolean; sending: boolean; onClick: () => void;
}) {
    return (
        <ControlTooltip title={title}>
            <span>
                <IconButton
                    onClick={onClick}
                    disabled={disabled}
                    size="small"
                    aria-label={label}
                    sx={{
                        bgcolor: 'primary.main',
                        color: 'primary.contrastText',
                        '&:hover': { bgcolor: 'primary.dark' },
                        '&.Mui-disabled': { bgcolor: 'action.selected', color: 'text.disabled' },
                    }}
                >
                    {sending ? <CircularProgress size={18} color="inherit" /> : <ArrowUpward fontSize="small" />}
                </IconButton>
            </span>
        </ControlTooltip>
    );
});

/**
 * The message box every Projects surface writes in. Enter sends on
 * desktop; on a phone Enter adds a line and Ctrl/Cmd+Enter sends. An IME's
 * Enter (confirming a candidate) never sends, and a send never runs twice.
 */
export function Composer({
    onSend, attach, attachBlocked, onAttachmentsChange, streaming, onStop, sendWhileStreaming, sendModes, insertable = true, disabled, canSubmit = true, placeholder, autoFocus, model, onModelChange, modelLabel, effort, onEffortChange, effortLabel, modelSource,
    context, contextCollapsible = false, contextLabel, leftSlot, modelSlot, inlineRow = false, compactToolbar = false, minRows = 1, seed, keepUntilSent, text: controlled, onTextChange, onAccepted, keysHint, slashCommands, commands, onManageCommands, onBtw, suggestion, history: historyEntries, historyKey,
}: ComposerProps) {
    const { t } = useTranslation('projects');
    const mobile = useMediaQuery(useTheme().breakpoints.down('sm'));
    // No Tab key to accept with: the suggestion is a chip to tap instead.
    const touch = useMediaQuery('(pointer: coarse)') || mobile;
    const [own, setOwn] = useState('');
    const text = controlled ?? own;
    const textRef = useRef(text);
    useLayoutEffect(() => { textRef.current = text; }, [text]);
    const setText = (v: string) => {
        textRef.current = v;
        if (onTextChange) onTextChange(v);
        else setOwn(v);
    };
    const [dragging, setDragging] = useState(false);
    const [contextOpen, setContextOpen] = useState(false);
    const [files, setFiles] = useState<Pending[]>([]);
    useLayoutEffect(() => { onAttachmentsChange?.(files.length > 0); }, [files.length, onAttachmentsChange]);
    // Up/Down recall earlier messages. An open menu takes the keys first: the
    // slash menu's handler returns before history sees them, and the + menu
    // holds focus. The suggestion (ghost text) hides while history.browsing.
    const history = useInputHistory({ value: text, onChange: setText, entries: historyEntries, storageKey: historyKey, enabled: !disabled });
    const browsingRef = useRef(false);
    useLayoutEffect(() => { browsingRef.current = history.browsing; }, [history.browsing]);
    const [attachError, setAttachError] = useState('');
    const fileInput = useRef<HTMLInputElement>(null);
    const nextKey = useRef(0);
    const uploading = files.some((f) => !f.done);
    const ready = files.flatMap((f) => (f.done ? [f.done] : []));
    const filesRef = useRef(files);
    filesRef.current = files;
    useEffect(() => () => filesRef.current.forEach((f) => f.preview && URL.revokeObjectURL(f.preview)), []);

    const addFiles = async (list: File[], pastedLines?: number) => {
        if (!attach || attachBlocked || list.length === 0) return;
        // Refuse an oversized file now, naming it and the limit, instead of
        // after the whole body has gone up and the server answered 413.
        const { accepted, rejected } = precheckUploads(list);
        setAttachError(rejected.map((r) => t('composer.uploadTooLarge', {
            name: r.file.name || 'file',
            size: formatBytes(r.size),
            limit: uploadLimitLabel(),
            over: formatBytes(r.over),
        })).join('\n'));
        if (accepted.length === 0) return;
        const added: Pending[] = accepted.map((f) => ({
            key: nextKey.current++,
            name: f.name || 'file',
            lines: pastedLines,
            preview: f.type.startsWith('image/') ? URL.createObjectURL(f) : undefined,
        }));
        setFiles((cur) => [...cur, ...added]);
        const drop = (keys: number[]) => setFiles((cur) => cur.filter((f) => {
            const gone = keys.includes(f.key);
            if (gone && f.preview) URL.revokeObjectURL(f.preview);
            return !gone;
        }));
        try {
            const stored = await attach(accepted);
            if (stored.length !== added.length) throw new Error(t('composer.attachFailed'));
            setFiles((cur) => cur.map((f) => {
                const i = added.findIndex((a) => a.key === f.key);
                return i < 0 ? f : { ...f, done: stored[i] };
            }));
        } catch (e) {
            drop(added.map((a) => a.key));
            setAttachError((e as Error).message || t('composer.attachFailed'));
        }
    };
    const removeFile = (key: number) => setFiles((cur) => cur.filter((f) => {
        if (f.key === key && f.preview) URL.revokeObjectURL(f.preview);
        return f.key !== key;
    }));

    const [sending, setSending] = useState(false);
    const sendingRef = useRef(false);
    const [stopping, setStopping] = useState(false);
    const stoppingRef = useRef(false);
    const inputRef = useRef<HTMLTextAreaElement>(null);
    // Whether the text needs more than one line. The attach (+) and send group
    // sit on the line while it is short and drop to a bottom row when it grows;
    // the input is wider there, so measuring the rendered textarea would flip
    // back as soon as the wider input fits the text on one line (a flicker on
    // every keystroke). Decide from the text against the width the input has
    // in the one-line layout instead, which does not depend on the mode.
    const [multi, setMulti] = useState(false);
    const gridRef = useRef<HTMLDivElement>(null);
    const attachRef = useRef<HTMLDivElement>(null);
    const actionsRef = useRef<HTMLDivElement>(null);
    const oneLine = useRef({ width: 0, font: '' });
    const canvasCtx = useRef<CanvasRenderingContext2D | null>(null);
    const measureLayout = useCallback(() => {
        const grid = gridRef.current;
        const el = inputRef.current;
        if (!grid || !el) return;
        const cs = getComputedStyle(el);
        const gap = parseFloat(getComputedStyle(grid).columnGap) || 0;
        oneLine.current = {
            width: grid.clientWidth - (attachRef.current?.offsetWidth ?? 0) - (actionsRef.current?.offsetWidth ?? 0) - 2 * gap,
            font: `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`,
        };
    }, []);
    const decideMulti = useCallback((value: string) => {
        if (value.includes('\n')) return true;
        const { width, font } = oneLine.current;
        if (width <= 0 || value === '') return false;
        canvasCtx.current ??= (() => { try { return document.createElement('canvas').getContext('2d'); } catch { return null; } })();
        const ctx = canvasCtx.current;
        if (!ctx) return false;
        ctx.font = font;
        return ctx.measureText(value).width > width;
    }, []);
    // While Up/Down page through history the box only grows: it keeps the
    // stacked layout and the tallest height it reached, so entries of different
    // lengths do not make it jump on every key. Leaving history (the draft back,
    // an edit, a send) lets it fit its text again.
    useLayoutEffect(() => {
        if (oneLine.current.width === 0) measureLayout();
        setMulti((was) => (history.browsing && was) || decideMulti(text));
    }, [text, history.browsing, measureLayout, decideMulti]);
    const heightFloor = useRef(0);
    useLayoutEffect(() => {
        const el = inputRef.current;
        if (!el) return;
        if (!history.browsing) {
            heightFloor.current = 0;
            el.style.minHeight = '';
            return;
        }
        heightFloor.current = Math.max(heightFloor.current, el.offsetHeight);
        el.style.minHeight = `${heightFloor.current}px`;
    }, [text, history.browsing]);
    useEffect(() => {
        const grid = gridRef.current;
        if (!grid || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(() => { measureLayout(); setMulti((was) => (browsingRef.current && was) || decideMulti(inputRef.current?.value ?? '')); });
        ro.observe(grid);
        if (attachRef.current) ro.observe(attachRef.current);
        if (actionsRef.current) ro.observe(actionsRef.current);
        return () => ro.disconnect();
    }, [measureLayout, decideMulti]);

    useEffect(() => {
        if (autoFocus) inputRef.current?.focus();
    }, [autoFocus]);

    useEffect(() => {
        if (seed) setText(seed);
        // Only a new seed puts text in the box.
    }, [seed]);

    const blockedByTurn = streaming && !sendWhileStreaming;
    const hasContent = text.trim() !== '' || ready.length > 0;
    const canSend = hasContent && !uploading && canSubmit && !blockedByTurn && !sending && !disabled;

    // "/btw <question>": answered beside the conversation. It bypasses the
    // running turn entirely — asking never waits for or disturbs one.
    const btwMatch = onBtw ? text.trim().match(BTW_RE) : null;
    const isBtw = btwMatch !== null;
    const btwQuestion = btwMatch ? btwMatch[1] ?? '' : '';
    const canBtw = isBtw && canSubmit && !uploading && !sending && !disabled;
    const canSubmitNow = canSend || canBtw;

    type BtwState =
        | { kind: 'idle' }
        | { kind: 'hint' }
        | { kind: 'loading'; question: string }
        | { kind: 'answer'; question: string; answer: string; synthetic?: boolean }
        | { kind: 'error'; question: string; message: string };
    const [btw, setBtw] = useState<BtwState>({ kind: 'idle' });
    const btwAbort = useRef<AbortController | null>(null);
    useEffect(() => () => btwAbort.current?.abort(), []);
    const closeBtw = () => {
        btwAbort.current?.abort();
        btwAbort.current = null;
        setBtw({ kind: 'idle' });
    };
    const askBtw = (question: string) => {
        if (!onBtw) return;
        if (question.trim() === '') {
            setBtw({ kind: 'hint' });
            inputRef.current?.focus();
            return;
        }
        btwAbort.current?.abort();
        const ac = new AbortController();
        btwAbort.current = ac;
        setBtw({ kind: 'loading', question });
        setText('');
        onBtw(question, ac.signal).then(
            (answer) => {
                if (!ac.signal.aborted && btwAbort.current === ac) {
                    setBtw({ kind: 'answer', question, answer: answer.answer, synthetic: answer.synthetic });
                }
            },
            (e) => {
                if (!ac.signal.aborted && btwAbort.current === ac) {
                    setBtw({ kind: 'error', question, message: (e as Error)?.message || t('composer.btwFailed') });
                }
            },
        );
    };

    // The "/" menu: built-ins first, then the config-defined commands, while
    // the first word is a strict prefix of a command's name. A complete name
    // closes it, so Enter sends the command.
    const allCommands: SlashCommand[] = [
        ...SLASH_COMMANDS,
        ...(commands ?? [])
            .slice()
            .sort((a, b) => a.name.localeCompare(b.name))
            .map((c) => ({ name: c.name, hint: c.arguments ? 'composer.commandsArgsHint' : '', description: c.description, literal: true, prompt: c.prompt, scope: c.scope })),
    ];
    const slash = slashCommands ? allCommands.filter((c) => /^\/[a-z0-9-]*$/.test(text) && c.name.startsWith(text.slice(1)) && c.name !== text.slice(1)) : [];
    const [slashPick, setSlashPick] = useState(0);
    const [plusMenu, setPlusMenu] = useState<HTMLElement | null>(null);
    const [slashClosed, setSlashClosed] = useState('');
    // A recalled "/co…" does not open the slash menu, so Up keeps browsing.
    const slashOpen = slash.length > 0 && slashClosed !== text && !disabled && !history.browsing;
    const slashActive = Math.min(slashPick, slash.length - 1);
    // The list scrolls inside its capped height: keep the highlighted row in view as Up/Down moves it.
    const slashActiveRef = useRef<HTMLDivElement>(null);
    useEffect(() => { slashActiveRef.current?.scrollIntoView?.({ block: 'nearest' }); }, [slashActive, slashOpen]);
    /** A row's hover text: its source, then the full description (cut to one line in the row), then the prompt. */
    const commandDescription = (c: SlashCommand) => (c.literal ? c.description : t(c.description));
    const commandTip = (c: SlashCommand) => [sourceTipKey(c) && t(sourceTipKey(c)), commandDescription(c), c.prompt !== commandDescription(c) && c.prompt]
        .filter(Boolean).join('\n\n');
    const pickSlash = (name: string) => {
        setText(`/${name} `);
        setSlashPick(0);
        inputRef.current?.focus();
    };

    // The suggestion shows only in an empty, idle box with nothing open over
    // it; Tab and → accept it only then, so they keep their usual meaning
    // whenever it is not on screen.
    const suggested = suggestion?.trim() ?? '';
    const showSuggestion = suggested !== '' && text === '' && files.length === 0 && !streaming && !disabled
        && !slashOpen && !plusMenu && btw.kind === 'idle' && !history.browsing;
    const ghost = showSuggestion && !touch;
    const acceptSuggestion = () => {
        setText(suggested);
        inputRef.current?.focus();
    };

    const submit = async (mode?: SendMode) => {
        if (isBtw) {
            // /btw is never a message: it is answered in the card above.
            if (canBtw) askBtw(btwQuestion);
            return;
        }
        if (!canSend || sendingRef.current) return;
        const value = text;
        sendingRef.current = true;
        setSending(true);
        if (!keepUntilSent) setText('');
        try {
            const ok = (await (mode ? onSend(value.trim(), ready, mode) : onSend(value.trim(), ready))) !== false;
            if (ok) {
                setFiles([]);
                history.record(value);
            }
            if (ok && keepUntilSent) {
                if (onAccepted) onAccepted(value);
                else if (textRef.current === value) setText('');
            } else if (ok) {
                onAccepted?.(value);
            } else if (!keepUntilSent && textRef.current === '') {
                setText(value);
            }
        } finally {
            sendingRef.current = false;
            setSending(false);
            inputRef.current?.focus();
        }
    };

    const stop = async () => {
        if (!onStop || stoppingRef.current) return;
        stoppingRef.current = true;
        setStopping(true);
        try {
            await onStop();
        } finally {
            stoppingRef.current = false;
            setStopping(false);
        }
    };

    const [modeMenu, setModeMenu] = useState<HTMLElement | null>(null);
    const showStop = streaming && onStop;
    // While a turn runs, Send shows next to Stop once there is something to send.
    const showSend = !showStop || (sendWhileStreaming && hasContent);

    // A turn is running and the host offers modes: the button says what Enter does.
    const modesAvailable = sendModes && streaming && sendWhileStreaming && showSend;
    const sendTitle = isBtw ? t('composer.btwSend') : !modesAvailable ? t('composer.send') : insertable ? t('composer.insert') : t('composer.sendNextTurn');
    const onSendClick = useEvent(() => void submit(modesAvailable && !insertable ? 'next_turn' : undefined));
    const sendButton = showSend && (
        <SendButton title={sendTitle} label={t('composer.sendShort')} disabled={!canSubmitNow} sending={sending} onClick={onSendClick} />
    );
    const modeButton = modesAvailable && (
        <>
            <ControlTooltip title={t('composer.sendOptions')} suppressed={!!modeMenu}>
                <span>
                    <IconButton
                        onClick={(e) => setModeMenu(e.currentTarget)}
                        disabled={!canSend}
                        size="small"
                        aria-label={t('composer.sendOptions')}
                        aria-haspopup="menu"
                        sx={{ color: 'text.secondary', ml: -0.5 }}
                    >
                        <ExpandMore fontSize="small" />
                    </IconButton>
                </span>
            </ControlTooltip>
            <Menu anchorEl={modeMenu} open={!!modeMenu} onClose={() => setModeMenu(null)} anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}>
                {/* Both modes stay usable while a turn runs. When the running
                    turn cannot take a message, Insert still sends it and the
                    server holds it for the next turn; the hint says so rather
                    than the frontend locking the choice. */}
                <MenuItem onClick={() => { setModeMenu(null); void submit('insert'); }}>
                    <ListItemText primary={t('composer.sendInsert')} secondary={t(insertable ? 'composer.sendInsertHint' : 'composer.sendInsertWillQueue')} slotProps={{ primary: { sx: { fontSize: fontSizes.base } }, secondary: { sx: { fontSize: fontSizes.sm } } }} />
                </MenuItem>
                <MenuItem onClick={() => { setModeMenu(null); void submit('next_turn'); }}>
                    <ListItemText primary={t('composer.sendNextTurnLabel')} secondary={t('composer.sendNextTurnHint')} slotProps={{ primary: { sx: { fontSize: fontSizes.base } }, secondary: { sx: { fontSize: fontSizes.sm } } }} />
                </MenuItem>
            </Menu>
        </>
    );
    const stopButton = showStop && (
        <ControlTooltip title={t('composer.stopTurn')}>
            <span>
                <IconButton
                    onClick={() => void stop()}
                    disabled={stopping}
                    size="small"
                    aria-label={t('composer.stop')}
                    sx={{ bgcolor: 'text.primary', color: 'background.paper', '&:hover': { bgcolor: 'text.secondary' } }}
                >
                    {stopping ? <CircularProgress size={18} color="inherit" /> : <Stop fontSize="small" />}
                </IconButton>
            </span>
        </ControlTooltip>
    );
    const hint = keysHint && !mobile && !leftSlot;
    // Nothing under the text: the buttons sit beside it and the box is one
    // line until the text grows. inlineRow keeps a caller's leftSlot (the
    // phone's settings icon) on that line.
    const inline = inlineRow || (!leftSlot && !modelSlot && !onModelChange && !onEffortChange && !hint);
    // The thread's composer: the box holds only the message (+ and send), and
    // the model/mode rows sit outside it as a quiet toolbar.
    const threadLayout = !!modelSlot;

    const onAttachPick = useEvent(() => fileInput.current?.click());
    const onAttachFiles = useEvent((list: File[]) => { void addFiles(list); });
    const attachButton = attach && (
        <AttachButton
            title={attachBlocked || t('composer.attachHint', { limit: uploadLimitLabel() })}
            label={t('composer.attach')}
            disabled={!!disabled || !!attachBlocked}
            thread={threadLayout}
            onPick={onAttachPick}
            onFiles={onAttachFiles}
            fileInput={fileInput}
        />
    );
    // One "+" beside the box: it opens a menu with files and, when the host
    // runs slash commands, the commands; picking one inserts "/name " into the
    // box, so arguments can be added before sending. Hover shows a custom
    // command's full prompt. Without commands it stays a direct attach button.
    const plusButton = slashCommands ? (
        <ControlTooltip title={t('composer.add')}>
            <span>
                <IconButton
                    size="small"
                    disabled={disabled}
                    onClick={(e) => setPlusMenu(e.currentTarget)}
                    aria-label={t('composer.add')}
                    aria-haspopup="menu"
                    sx={{ color: 'text.secondary' }}
                >
                    <Add fontSize="small" />
                </IconButton>
                {attach && <FileInput onFiles={onAttachFiles} fileInput={fileInput} />}
            </span>
        </ControlTooltip>
    ) : attachButton;
    const plusMenuNode = slashCommands && (
        <Menu
            anchorEl={plusMenu}
            open={!!plusMenu}
            onClose={() => setPlusMenu(null)}
            anchorOrigin={{ vertical: 'top', horizontal: 'left' }}
            transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
            slotProps={{ paper: { sx: { minWidth: 320, maxWidth: 460, maxHeight: PLUS_MAX_HEIGHT } } }}
        >
            {allCommands.map((c) => (
                <Tooltip
                    key={c.name}
                    placement="right"
                    enterDelay={400}
                    title={(
                        <Box component="span" sx={{ display: 'block', whiteSpace: 'pre-wrap', fontSize: fontSizes.sm }}>
                            {c.literal && <Box component="span" sx={{ display: 'block', fontFamily: fontMono, fontWeight: 600, mb: 0.5 }}>/{c.name}</Box>}
                            {sourceTipKey(c) && <Box component="span" sx={{ display: 'block', opacity: 0.8, mb: 0.5, fontFamily: 'inherit' }}>{t(sourceTipKey(c))}</Box>}
                            {commandDescription(c)}
                            {c.prompt && c.prompt !== commandDescription(c) && <Box component="span" sx={{ display: 'block', mt: 0.5, fontFamily: fontMono }}>{c.prompt}</Box>}
                        </Box>
                    )}
                >
                    <MenuItem onClick={() => { setPlusMenu(null); pickSlash(c.name); }} sx={{ gap: 1 }}>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${KIND_COL}` }}>{kindKey(c) && t(kindKey(c))}</Typography>
                        <Box component="span" sx={{ fontFamily: fontMono, fontWeight: 600, fontSize: fontSizes.base, flexShrink: 0.3, maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>/{c.name}</Box>
                        {c.hint && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ flexShrink: 2, minWidth: 0 }}>{t(c.hint)}</Typography>}
                        <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ ml: 'auto', pl: 2, textAlign: 'right', maxWidth: 220, flex: '1 1 0', minWidth: 0 }}>{c.literal ? c.description : t(c.description)}</Typography>
                        <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${SOURCE_COL}`, textAlign: 'right' }}>{sourceKey(c) && t(sourceKey(c))}</Typography>
                    </MenuItem>
                </Tooltip>
            ))}
            {/* The bottom action area: commands are the list's content, the
                actions that are not one of them stay fixed below it, so the
                first row is always a command whether or not files can attach. */}
            {(attach || onManageCommands) && <Divider sx={{ my: 0.5 }} />}
            {attach && (
                <MenuItem
                    disabled={!!disabled || !!attachBlocked}
                    title={attachBlocked || t('composer.attachHint', { limit: uploadLimitLabel() })}
                    onClick={() => { setPlusMenu(null); onAttachPick(); }}
                    sx={{ gap: 1 }}
                >
                    <Attach fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{t('composer.attach')}</Box>
                </MenuItem>
            )}
            {onManageCommands && (
                <MenuItem onClick={() => { setPlusMenu(null); onManageCommands(); }} sx={{ gap: 1 }}>
                    <Settings fontSize="small" sx={{ color: 'text.secondary' }} />
                    <Box component="span">{t('project.commands.manage')}</Box>
                </MenuItem>
            )}
        </Menu>
    );
    const chips = (files.length > 0 || attachError !== '') && (
        <Box sx={{ mb: 1 }}>
            {files.length > 0 && (
                <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.75 }}>
                    {files.map((f) => (
                        <Box
                            key={f.key}
                            sx={{ display: 'flex', alignItems: 'center', gap: 0.75, pl: f.preview ? 0.5 : 1, pr: 0.5, py: 0.5, borderRadius: radius.row, border: 1, borderColor: 'divider', maxWidth: 240 }}
                        >
                            {f.preview
                                ? <Box component="img" src={f.preview} alt="" sx={{ width: 28, height: 28, borderRadius: radius.chip, objectFit: 'cover' }} />
                                : <Description fontSize="small" sx={{ color: 'text.secondary', flexShrink: 0 }} />}
                            <Typography variant="caption" noWrap sx={{ minWidth: 0 }}>
                                {f.lines !== undefined ? t('composer.pastedText', { count: f.lines }) : f.name}
                            </Typography>
                            {f.done
                                ? <IconButton size="small" onClick={() => removeFile(f.key)} aria-label={t('composer.removeAttachment', { name: f.name })} sx={{ p: 0.25 }}><Close sx={{ fontSize: 14 }} /></IconButton>
                                : <CircularProgress size={14} sx={{ mx: 0.5 }} />}
                        </Box>
                    ))}
                </Box>
            )}
            {attachError !== '' && <Typography variant="caption" color="error" role="alert" sx={{ display: 'block', mt: 0.5, whiteSpace: 'pre-line' }}>{attachError}</Typography>}
        </Box>
    );

    const input = (
        <InputBase
            inputRef={inputRef}
            multiline
            minRows={minRows}
            maxRows={mobile ? 6 : 14}
            fullWidth
            value={text}
            disabled={disabled}
            placeholder={ghost ? suggested : placeholder ?? t('composer.placeholder')}
            inputProps={{ 'aria-label': placeholder ?? t('composer.placeholder'), ...(ghost && { 'aria-description': t('composer.suggestionHint', { text: suggested }) }) }}
            endAdornment={ghost ? (
                <Box component="kbd" aria-hidden sx={{ alignSelf: 'center', ml: 1, px: 0.75, py: 0.125, border: 1, borderColor: 'divider', borderRadius: radius.chip, fontFamily: 'inherit', fontSize: fontSizes.micro, color: 'text.secondary', whiteSpace: 'nowrap', flexShrink: 0 }}>
                    {t('composer.suggestionKey')}
                </Box>
            ) : undefined}
            onChange={(e) => setText(e.target.value)}
            onPaste={attach && !attachBlocked ? (e) => {
                const pasted = Array.from(e.clipboardData.files);
                if (pasted.length > 0) {
                    e.preventDefault();
                    void addFiles(pasted);
                    return;
                }
                const long = e.clipboardData.getData('text/plain');
                if (isLongText(long)) {
                    e.preventDefault();
                    void addFiles([pastedTextFile(long)], lineCount(long));
                }
            } : undefined}
            onKeyDown={(e) => {
                if (ghost && !e.nativeEvent.isComposing && (e.key === 'Tab' || e.key === 'ArrowRight') && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
                    e.preventDefault();
                    acceptSuggestion();
                    return;
                }
                if (slashOpen && !e.nativeEvent.isComposing) {
                    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                        e.preventDefault();
                        setSlashPick((slashActive + (e.key === 'ArrowDown' ? 1 : slash.length - 1)) % slash.length);
                        return;
                    }
                    if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
                        e.preventDefault();
                        pickSlash(slash[slashActive].name);
                        return;
                    }
                    if (e.key === 'Escape') {
                        e.preventDefault();
                        setSlashClosed(text);
                        return;
                    }
                }
                if (history.onKeyDown(e)) return;
                if (e.key === 'Escape' && btw.kind !== 'idle') {
                    e.preventDefault();
                    closeBtw();
                    return;
                }
                if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && (!mobile || e.ctrlKey || e.metaKey)) {
                    e.preventDefault();
                    void submit(modesAvailable && (e.altKey || !insertable) ? 'next_turn' : undefined);
                }
            }}
            sx={{ fontSize: fontSizes.base, lineHeight: 1.65, color: 'text.primary', ...(inline && { py: 0.5 }) }}
        />
    );

    const slashMenu = slashOpen && (
        <Paper
            role="listbox"
            aria-label={t('composer.commands')}
            elevation={3}
            sx={{ position: 'absolute', left: 0, right: 0, bottom: '100%', mb: 0.75, py: 0.5, borderRadius: radius.row, zIndex: 2, maxHeight: SLASH_MAX_HEIGHT, overflowY: 'auto', overscrollBehavior: 'contain' }}
        >
            {slash.map((c, i) => (
                <Box
                    key={c.name}
                    ref={i === slashActive ? slashActiveRef : undefined}
                    role="option"
                    aria-selected={i === slashActive}
                    title={commandTip(c)}
                    onMouseDown={(e) => { e.preventDefault(); pickSlash(c.name); }}
                    onMouseEnter={() => setSlashPick(i)}
                    sx={{ display: 'flex', alignItems: 'baseline', gap: 1, px: 1.5, py: 0.75, cursor: 'pointer', bgcolor: i === slashActive ? 'action.selected' : 'transparent' }}
                >
                    <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${KIND_COL}` }}>{kindKey(c) && t(kindKey(c))}</Typography>
                    <Typography component="span" title={`/${c.name}`} sx={{ fontFamily: fontMono, fontSize: fontSizes.base, fontWeight: 600, flexShrink: 0.3, maxWidth: '40%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>/{c.name}</Typography>
                    {c.hint && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ flexShrink: 2, minWidth: 0 }}>{t(c.hint)}</Typography>}
                    <Typography component="span" variant="body2" color="text.secondary" noWrap sx={{ ml: 'auto', textAlign: 'right', flex: '1 1 0', minWidth: '10ch' }}>{c.literal ? c.description : t(c.description)}</Typography>
                    <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${SOURCE_COL}`, textAlign: 'right' }}>{sourceKey(c) && t(sourceKey(c))}</Typography>
                </Box>
            ))}
        </Paper>
    );

    const btwCard = btw.kind !== 'idle' && (
        <Paper
            role="status"
            aria-live="polite"
            elevation={3}
            sx={{ position: 'absolute', left: 0, right: 0, bottom: '100%', mb: 0.75, px: 1.5, py: 1.25, borderRadius: radius.row, zIndex: 2, border: 1, borderColor: 'divider', bgcolor: 'background.paper' }}
        >
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Typography component="span" variant="caption" sx={{ fontFamily: fontMono, fontWeight: 600, color: 'text.secondary', whiteSpace: 'nowrap' }}>
                    {t('composer.btwLabel')}
                </Typography>
                {btw.kind !== 'hint' && (
                    <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ minWidth: 0, flex: 1 }}>
                        {btw.question}
                    </Typography>
                )}
                <IconButton size="small" onClick={closeBtw} aria-label={t('composer.btwClose')} sx={{ p: 0.25, ml: 'auto' }}>
                    <Close sx={{ fontSize: 16 }} />
                </IconButton>
            </Box>
            {btw.kind === 'hint' && (
                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>{t('composer.btwEmpty')}</Typography>
            )}
            {btw.kind === 'loading' && (
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mt: 0.5 }}>
                    <CircularProgress size={14} />
                    <Typography variant="body2" color="text.secondary">{t('composer.btwAsking')}</Typography>
                    <Button size="small" color="inherit" onClick={closeBtw} sx={{ ml: 'auto', color: 'text.secondary' }}>{t('composer.btwCancel')}</Button>
                </Box>
            )}
            {btw.kind === 'answer' && (
                <>
                    <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{btw.answer}</Typography>
                    {btw.synthetic && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>{t('composer.btwSynthetic')}</Typography>}
                </>
            )}
            {btw.kind === 'error' && (
                <Typography variant="body2" color="error" role="alert" sx={{ mt: 0.5, whiteSpace: 'pre-wrap' }}>{btw.message}</Typography>
            )}
        </Paper>
    );

    return (
        <Box sx={{ position: 'relative' }}>
        {slashMenu}
        {plusMenuNode}
        {btwCard}
        <Paper
            variant="outlined"
            sx={{
                borderRadius: radius.card,
                px: inline ? 1.5 : 1.75,
                pt: inline ? 0.75 : 1.25,
                pb: 0.75,
                bgcolor: 'background.paper',
                boxShadow: elevation.faint,
                transition: 'border-color .15s, box-shadow .15s',
                '&:focus-within': { borderColor: 'primary.main', boxShadow: (theme) => `0 0 0 3px ${theme.palette.action.selected}` },
                ...(dragging && { borderColor: 'primary.main', borderStyle: 'dashed' }),
            }}
            onDragOver={attach && !attachBlocked ? (e) => {
                if (!e.dataTransfer.types.includes('Files')) return;
                e.preventDefault();
                setDragging(true);
            } : undefined}
            onDragLeave={attach && !attachBlocked ? () => setDragging(false) : undefined}
            onDrop={attach && !attachBlocked ? (e) => {
                if (e.dataTransfer.files.length === 0) return;
                e.preventDefault();
                setDragging(false);
                void addFiles(Array.from(e.dataTransfer.files));
            } : undefined}
        >
            {context && contextCollapsible && (
                <Button size="small" color="inherit" onClick={() => setContextOpen((open) => !open)} aria-expanded={contextOpen}
                    endIcon={<DisclosureChevron open={contextOpen} />} sx={{ color: 'text.secondary', textTransform: 'none', mb: 0.5, px: 0.5 }}>
                    {contextLabel ?? t('composer.settings', { defaultValue: 'Session settings' })}
                </Button>
            )}
            {context && (!contextCollapsible || contextOpen) && (
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', rowGap: 0.5, mb: 1.25, pb: 1, borderBottom: 1, borderColor: 'divider' }}>{context}</Box>
            )}
            {chips}
            {showSuggestion && touch && (
                <Box sx={{ mb: 0.75 }}>
                    <Button
                        size="small"
                        variant="outlined"
                        color="inherit"
                        onClick={acceptSuggestion}
                        aria-label={t('composer.suggestionUse', { text: suggested })}
                        sx={{ textTransform: 'none', borderColor: 'divider', color: 'text.secondary', borderRadius: radius.chip, maxWidth: '100%', justifyContent: 'flex-start' }}
                    >
                        <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{suggested}</Box>
                    </Button>
                </Box>
            )}
            {inline ? (
                <Box sx={{ display: 'flex', alignItems: 'flex-end', gap: 1 }}>
                    {plusButton}
                    {leftSlot}
                    {input}
                    {sendButton}
                    {modeButton}
                    {stopButton}
                </Box>
            ) : threadLayout ? (
                <Box ref={gridRef} data-testid="composer-grid" data-layout={multi ? 'stacked' : 'row'} sx={{
                    display: 'grid',
                    gridTemplateColumns: 'auto minmax(0, 1fr) auto',
                    gridTemplateAreas: multi ? '"input input input" "attach . actions"' : '"attach input actions"',
                    columnGap: 1,
                    rowGap: multi ? 0.75 : 0,
                    alignItems: 'center',
                    minWidth: 0,
                }}>
                    <Box ref={attachRef} sx={{ gridArea: 'attach', display: 'inline-flex', justifySelf: 'start', gap: 0.25 }}>{plusButton}</Box>
                    <Box sx={{ gridArea: 'input', minWidth: 0 }}>{input}</Box>
                    <Box ref={actionsRef} sx={{ gridArea: 'actions', display: 'flex', alignItems: 'center', gap: 0.5, justifySelf: 'end' }}>
                        {sendButton}
                        {modeButton}
                        {stopButton}
                    </Box>
                </Box>
            ) : (
                <>
                    {input}
                    <Box sx={{ display: 'flex', alignItems: compactToolbar ? 'flex-end' : 'center', gap: compactToolbar ? 0.5 : 1, mt: 0.75 }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: compactToolbar ? 0.25 : 1, flex: 1, minWidth: 0, flexWrap: 'wrap' }}>
                            {plusButton}
                            {leftSlot}
                            {hint && <Typography variant="caption" color="text.secondary">{t('composer.keys')}</Typography>}
                        </Box>
                        {onModelChange && <ModelPicker value={model ?? ''} onChange={onModelChange} label={modelLabel} source={modelSource} disabled={disabled} />}
                        {onEffortChange && <EffortPicker value={effort ?? ''} onChange={onEffortChange} label={effortLabel} disabled={disabled} />}
                        {sendButton}
                        {modeButton}
                        {stopButton}
                    </Box>
                </>
            )}
        </Paper>
        {threadLayout && (modelSlot || leftSlot) && (
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.5, mt: 0.75, px: 1.75, minWidth: 0 }}>
                {modelSlot}
                {leftSlot}
            </Box>
        )}
        </Box>
    );
}

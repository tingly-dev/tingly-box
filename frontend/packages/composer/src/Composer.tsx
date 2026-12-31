import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react';
import { Box, Button, CircularProgress, IconButton, InputBase, ListItemText, Menu, MenuItem, Paper, Typography, useMediaQuery, useTheme } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { formatBytes, isLongText, lineCount, pastedTextFile, splitBySize } from './files';
import { ArrowUpward, Close, Description, ExpandMore, Stop } from './icons';
import { ComposerPlusButton, ComposerPlusMenu, KIND_COL, SOURCE_COL, commandTip, type SlashCommand } from './ComposerPlusMenu';
import { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
import { DisclosureChevron } from '@tingly/ui/components/Disclosure';
import { composerTokens } from './tokens';
import { radius } from '@tingly/ui/theme/radius';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { elevation } from '@tingly/ui/theme/elevation';
import { useInputHistory, type HistoryItem } from '@tingly/ui/hooks/useInputHistory';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transitions } from '@tingly/ui/theme/motion';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';
import { fontWeights } from '@tingly/ui/theme/text';

/** The command lists show about eight rows, less when the window is short,
 * and scroll inside; a row's description is one line, the full text on hover. */
const SLASH_MAX_HEIGHT = 'min(18rem, 40vh)';

/** A /btw command: only the whole message counts, and the name is case-insensitive. */
const BTW_RE = /^\/btw(?:\s+([\s\S]*))?$/i;

/** What a side question answers. */
export interface BtwAnswer {
    question_id?: string;
    answer_id?: string;
    answer: string;
    /** Set when the agent could not answer directly (it tried to call a tool, say). */
    synthetic?: boolean;
}

/** A stored file the host sends with a message; the composer reads only these two fields. */
export interface ComposerAttachment {
    name: string;
    /** Where the host stored it; two attachments with one path are one file. */
    path: string;
}

/** A file on its way into the message: uploading, ready, or refused. */
interface Pending<A extends ComposerAttachment> {
    key: number;
    name: string;
    /** Lines of a long paste stored as a file; the chip says so instead of a file name. */
    lines?: number;
    /** Local preview of an image while and after it uploads. */
    preview?: string;
    done?: A;
}

/**
 * How a message meets a running turn. "insert" (the default, sent with no
 * mode) puts it into the turn: the model reads it at its next step, after the
 * running tool call. "next_turn" holds it until the turn ends. Stopping a
 * turn is the Stop button, not a way of sending.
 */
export type SendMode = 'insert' | 'next_turn';

export interface ComposerProps<A extends ComposerAttachment = ComposerAttachment> {
    /**
     * Returns false to keep the text in the box (e.g. the send failed). The
     * mode is only passed when the user chose one from the send menu.
     */
    onSend: (text: string, attachments: A[], mode?: SendMode) => Promise<boolean | void> | boolean | void;
    /**
     * Stores files for the message and returns what to send with it. Setting
     * it turns on the attach button, dropping files and pasting (a long
     * paste becomes a text file). It is called as soon as files are picked,
     * pasted or dropped; their chips spin until it resolves, and a rejection's
     * message shows under the chips.
     */
    attach?: (files: File[]) => Promise<A[]>;
    /** The file picker's `accept`, for a host that takes only some kinds of file. */
    accept?: string;
    /** Bytes one file may weigh; a larger one is refused before `attach`, naming the limit. */
    maxUploadBytes?: number;
    /** Files one message may carry; more are refused before `attach`, saying how many fit. */
    maxFiles?: number;
    /** Why attaching is unavailable right now; shows the button disabled with this hint, and ignores paste and drop of files. */
    attachBlocked?: string;
    /** Reports whether the draft contains pending or uploaded files. */
    onAttachmentsChange?: (hasAttachments: boolean) => void;
    /**
     * Told the stored files in the box whenever they change: one added,
     * taken off, or all sent. A host that remounts the composer (moving it
     * to another place) keeps them and gives them back with `attachSeed`.
     */
    onReadyChange?: (ready: A[]) => void;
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
    /** Controls at the end of the toolbar row, before send (a host's model and effort pickers). Setting it gives the box that row. */
    toolbarEnd?: ReactNode;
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
    /** Lines the box grows to before it scrolls (6 on a phone, 14 otherwise). */
    maxRows?: number;
    /** A fixed number of lines: the box stops growing with its text and scrolls inside (a height the person dragged). */
    rows?: number;
    /** The box's accessible name when it should not be the placeholder. */
    ariaLabel?: string;
    /** Text to place in the box when it changes (e.g. a refused first message). */
    seed?: string;
    /**
     * Files already stored to add to the message when it changes (a sent
     * file attached again from its menu). One already in the box is not added twice.
     */
    attachSeed?: A[];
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
    /** Typing "/" at the start offers `commands`, and the + menu lists them. */
    slashCommands?: boolean;
    /**
     * The commands the host runs, in the order to list them. Selecting one
     * inserts "/name "; the host expands it when the message is sent.
     */
    commands?: SlashCommand[];
    /** An item under the commands in the + menu that opens the host's command editor. */
    manageCommands?: { label: string; onClick: () => void };
    /**
     * Answers a "/btw question" beside the conversation. The answer shows in
     * a dismissible card above the box and is never sent as a message; the
     * request is aborted when the card is closed.
     */
    onBtw?: (question: string, signal: AbortSignal) => Promise<BtwAnswer>;
    /** Drawn beside the side question's line and under its answer, with the event id it is about (a host's bookmark button). */
    btwAction?: (id: string) => ReactNode;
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
    /**
     * Keys in the box go here before the composer's own (menus, history,
     * Enter); return true when the key was handled.
     */
    onKeyDown?: (e: KeyboardEvent<HTMLTextAreaElement>) => boolean;
    /** Told when the box gets and loses the keyboard. */
    onFocusChange?: (focused: boolean) => void;
    /** The text box, for a host that moves the keyboard into it. */
    inputRef?: RefObject<HTMLTextAreaElement | null>;
    /** Added to the root; the parts carry stable classes too (composer-card, send, stop, attach-chip). */
    className?: string;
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
const FileInput = memo(function FileInput({ onFiles, fileInput, accept }: {
    onFiles: (files: File[]) => void; fileInput: React.RefObject<HTMLInputElement | null>; accept?: string;
}) {
    return (
        <input
            ref={fileInput}
            type="file"
            multiple
            hidden
            accept={accept}
            data-testid="composer-file-input"
            onChange={(e) => {
                onFiles(Array.from(e.target.files ?? []));
                e.target.value = '';
            }}
        />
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
                    className={disabled ? 'send' : 'send ready'}
                    sx={{
                        bgcolor: 'primary.main',
                        color: 'primary.contrastText',
                        '&:hover': { bgcolor: 'primary.dark' },
                        '&.Mui-disabled': { bgcolor: 'action.selected', color: 'text.disabled' },
                    }}
                >
                    {sending ? <CircularProgress size={composerTokens.spinner.button} color="inherit" /> : <ArrowUpward fontSize="small" />}
                </IconButton>
            </span>
        </ControlTooltip>
    );
});

/**
 * The message box. Projects and Tingly Design both write in it; what is
 * theirs (commands, pickers, the target of a request) comes in through props
 * and slots, so the core knows neither. Enter sends on
 * desktop; on a phone Enter adds a line and Ctrl/Cmd+Enter sends. An IME's
 * Enter (confirming a candidate) never sends, and a send never runs twice.
 */
export function Composer<A extends ComposerAttachment = ComposerAttachment>({
    onSend, attach, accept, maxUploadBytes, maxFiles, attachBlocked, onAttachmentsChange, onReadyChange, streaming, onStop, sendWhileStreaming, sendModes, insertable = true, disabled, canSubmit = true, placeholder, autoFocus, toolbarEnd,
    context, contextCollapsible = false, contextLabel, leftSlot, modelSlot, inlineRow = false, compactToolbar = false, minRows = 1, maxRows, rows, ariaLabel, seed, attachSeed, keepUntilSent, text: controlled, onTextChange, onAccepted, keysHint, slashCommands, commands, manageCommands, onBtw, btwAction, suggestion, history: historyEntries, historyKey,
    onKeyDown: hostKeyDown, onFocusChange, inputRef: hostInputRef, className,
}: ComposerProps<A>) {
    const { t } = useTranslation('composer');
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
    const [files, setFiles] = useState<Pending<A>[]>([]);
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
    const readyNow = useRef(ready);
    readyNow.current = ready;
    const readyKey = ready.map((a) => a.path).join('\n');
    const tellReady = useEvent(() => onReadyChange?.(readyNow.current));
    const readyTold = useRef(false);
    useEffect(() => {
        // nothing to tell before the first file
        if (!readyTold.current && readyKey === '') return;
        readyTold.current = true;
        tellReady();
    }, [readyKey, tellReady]);
    const filesRef = useRef(files);
    filesRef.current = files;
    useEffect(() => () => filesRef.current.forEach((f) => f.preview && URL.revokeObjectURL(f.preview)), []);

    const addFiles = async (list: File[], pastedLines?: number) => {
        if (!attach || attachBlocked || list.length === 0) return;
        // Refuse an oversized file now, naming it and the limit, instead of
        // after the whole body has gone up and the server answered 413.
        const sized = maxUploadBytes === undefined ? { accepted: list, rejected: [] } : splitBySize(list, maxUploadBytes);
        const room = maxFiles === undefined ? sized.accepted.length : Math.max(0, maxFiles - filesRef.current.length);
        const accepted = sized.accepted.slice(0, room);
        setAttachError([
            ...sized.rejected.map((r) => t('uploadTooLarge', {
                name: r.file.name || 'file',
                size: formatBytes(r.size),
                limit: formatBytes(maxUploadBytes ?? 0),
                over: formatBytes(r.over),
            })),
            ...(accepted.length < sized.accepted.length ? [t('tooMany', { count: maxFiles })] : []),
        ].join('\n'));
        if (accepted.length === 0) return;
        const added: Pending<A>[] = accepted.map((f) => ({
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
            if (stored.length !== added.length) throw new Error(t('attachFailed'));
            setFiles((cur) => cur.map((f) => {
                const i = added.findIndex((a) => a.key === f.key);
                return i < 0 ? f : { ...f, done: stored[i] };
            }));
        } catch (e) {
            drop(added.map((a) => a.key));
            setAttachError((e as Error).message || t('attachFailed'));
        }
    };
    useEffect(() => {
        if (!attachSeed?.length || !attach || attachBlocked) return;
        setFiles((cur) => {
            const have = new Set(cur.flatMap((f) => (f.done ? [f.done.path] : [])));
            const add = attachSeed.filter((a) => !have.has(a.path));
            return add.length === 0 ? cur : [...cur, ...add.map((a) => ({ key: nextKey.current++, name: a.name, done: a }))];
        });
        // Only a new seed adds files.
    }, [attachSeed]);
    const removeFile = (key: number) => setFiles((cur) => cur.filter((f) => {
        if (f.key === key && f.preview) URL.revokeObjectURL(f.preview);
        return f.key !== key;
    }));

    const [sending, setSending] = useState(false);
    const sendingRef = useRef(false);
    const [stopping, setStopping] = useState(false);
    const stoppingRef = useRef(false);
    const ownInputRef = useRef<HTMLTextAreaElement>(null);
    const inputRef = hostInputRef ?? ownInputRef;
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
        | ({ kind: 'answer'; question: string } & BtwAnswer)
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
                    setBtw({ kind: 'answer', question, ...answer });
                }
            },
            (e) => {
                if (!ac.signal.aborted && btwAbort.current === ac) {
                    setBtw({ kind: 'error', question, message: (e as Error)?.message || t('btwFailed') });
                }
            },
        );
    };

    // The "/" menu: built-ins first, then the config-defined commands, while
    // the first word is a strict prefix of a command's name. A complete name
    // closes it, so Enter sends the command.
    const allCommands: SlashCommand[] = commands ?? [];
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
    const sendTitle = isBtw ? t('btwSend') : !modesAvailable ? t('send') : insertable ? t('insert') : t('sendNextTurn');
    const onSendClick = useEvent(() => void submit(modesAvailable && !insertable ? 'next_turn' : undefined));
    const sendButton = showSend && (
        <SendButton title={sendTitle} label={t('sendShort')} disabled={!canSubmitNow} sending={sending} onClick={onSendClick} />
    );
    const modeButton = modesAvailable && (
        <>
            <ControlTooltip title={t('sendOptions')} suppressed={!!modeMenu}>
                <span>
                    <IconButton
                        onClick={(e) => setModeMenu(e.currentTarget)}
                        disabled={!canSend}
                        size="small"
                        aria-label={t('sendOptions')}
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
                    <ListItemText primary={t('sendInsert')} secondary={t(insertable ? 'sendInsertHint' : 'sendInsertWillQueue')} slotProps={{ primary: { sx: { fontSize: fontSizes.base } }, secondary: { sx: { fontSize: fontSizes.sm } } }} />
                </MenuItem>
                <MenuItem onClick={() => { setModeMenu(null); void submit('next_turn'); }}>
                    <ListItemText primary={t('sendNextTurnLabel')} secondary={t('sendNextTurnHint')} slotProps={{ primary: { sx: { fontSize: fontSizes.base } }, secondary: { sx: { fontSize: fontSizes.sm } } }} />
                </MenuItem>
            </Menu>
        </>
    );
    const stopButton = showStop && (
        <ControlTooltip title={t('stopTurn')}>
            <span>
                <IconButton
                    onClick={() => void stop()}
                    disabled={stopping}
                    size="small"
                    aria-label={t('stop')}
                    className="send stop"
                    sx={{ bgcolor: 'text.primary', color: 'background.paper', '&:hover': { bgcolor: 'text.secondary' } }}
                >
                    {stopping ? <CircularProgress size={composerTokens.spinner.button} color="inherit" /> : <Stop fontSize="small" />}
                </IconButton>
            </span>
        </ControlTooltip>
    );
    const hint = keysHint && !mobile && !leftSlot;
    // Nothing under the text: the buttons sit beside it and the box is one
    // line until the text grows. inlineRow keeps a caller's leftSlot (the
    // phone's settings icon) on that line.
    const inline = inlineRow || (!leftSlot && !modelSlot && !toolbarEnd && !hint);
    // The thread's composer: the box holds only the message (+ and send), and
    // the model/mode rows sit outside it as a quiet toolbar.
    const threadLayout = !!modelSlot;

    const onAttachPick = useEvent(() => fileInput.current?.click());
    const onAttachFiles = useEvent((list: File[]) => { void addFiles(list); });
    const onPlusOpen = useEvent((anchor: HTMLElement) => setPlusMenu(anchor));
    // Every composer has the same "+": it opens one menu with what the host
    // offers (commands when it runs them, files when it takes them, managing
    // skills when it can). Nothing usable in it disables the button, and its
    // tooltip says why (e.g. no folder picked yet).
    const hasPlus = !!attach || !!slashCommands;
    const plusUsable = !!slashCommands || (!!attach && !attachBlocked);
    // A stable element, so the memoized + button does not re-render on every keystroke.
    const takesFiles = !!attach;
    const fileInputNode = useMemo(() => (takesFiles ? <FileInput onFiles={onAttachFiles} fileInput={fileInput} accept={accept} /> : undefined), [takesFiles, onAttachFiles, accept]);
    const plusButton = hasPlus && (
        <ComposerPlusButton
            disabled={!!disabled || !plusUsable}
            blockedReason={!plusUsable ? attachBlocked : undefined}
            open={!!plusMenu}
            onOpen={onPlusOpen}
            fileInput={fileInputNode}
        />
    );
    const plusMenuNode = hasPlus && (
        <ComposerPlusMenu
            anchor={plusMenu}
            onClose={() => setPlusMenu(null)}
            commands={slashCommands ? allCommands : []}
            onPickCommand={pickSlash}
            attach={attach && { blocked: attachBlocked, hint: maxUploadBytes === undefined ? undefined : t('attachHint', { limit: formatBytes(maxUploadBytes) }), disabled: !!disabled || !!attachBlocked, onPick: onAttachPick }}
            manageCommands={slashCommands ? manageCommands : undefined}
        />
    );
    const chips = (files.length > 0 || attachError !== '') && (
        <Box sx={{ mb: 1 }}>
            {files.length > 0 && (
                <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.75 }}>
                    {files.map((f) => (
                        <Box
                            key={f.key}
                            className="attach-chip"
                            sx={{ display: 'flex', alignItems: 'center', gap: 0.75, pl: f.preview ? 0.5 : 1, pr: 0.5, py: 0.5, borderRadius: radius.row, border: 1, borderColor: 'divider', maxWidth: composerTokens.attachmentChip }}
                        >
                            {f.preview
                                ? <Box component="img" src={f.preview} alt="" sx={{ width: composerTokens.thumb, height: composerTokens.thumb, borderRadius: radius.chip, objectFit: 'cover' }} />
                                : <Description fontSize="small" sx={{ color: 'text.secondary', flexShrink: 0 }} />}
                            <Typography variant="caption" noWrap className="name" sx={{ minWidth: 0 }}>
                                {f.lines !== undefined ? t('pastedText', { count: f.lines }) : f.done?.name ?? f.name}
                            </Typography>
                            {f.done
                                ? <IconButton size="small" className="x" onClick={() => removeFile(f.key)} aria-label={t('removeAttachment', { name: f.name })} sx={{ p: iconButtonPadding.inline }}><Close sx={{ fontSize: iconSize.xs }} /></IconButton>
                                : <CircularProgress size={composerTokens.spinner.inline} sx={{ mx: 0.5 }} />}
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
            {...(rows === undefined
                ? { minRows, maxRows: maxRows ?? (mobile ? composerTokens.maxRows.phone : composerTokens.maxRows.desktop) }
                : { rows })}
            fullWidth
            value={text}
            disabled={disabled}
            placeholder={ghost ? suggested : placeholder ?? t('placeholder')}
            inputProps={{ 'aria-label': ariaLabel ?? placeholder ?? t('placeholder'), ...(ghost && { 'aria-description': t('suggestionHint', { text: suggested }) }) }}
            endAdornment={ghost ? (
                <Box component="kbd" aria-hidden sx={{ alignSelf: 'center', ml: 1, px: 0.75, py: 0.25, border: 1, borderColor: 'divider', borderRadius: radius.chip, fontFamily: 'inherit', fontSize: fontSizes.micro, color: 'text.secondary', whiteSpace: 'nowrap', flexShrink: 0 }}>
                    {t('suggestionKey')}
                </Box>
            ) : undefined}
            onChange={(e) => setText(e.target.value)}
            onFocus={onFocusChange && (() => onFocusChange(true))}
            onBlur={onFocusChange && (() => onFocusChange(false))}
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
                if (hostKeyDown?.(e as KeyboardEvent<HTMLTextAreaElement>)) return;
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
            sx={{ fontSize: fontSizes.base, lineHeight: composerTokens.leading, color: 'text.primary', ...(inline && { py: 0.5 }) }}
        />
    );

    const slashMenu = slashOpen && (
        <Paper
            role="listbox"
            aria-label={t('commands')}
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
                    <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${KIND_COL}` }}>{c.kind}</Typography>
                    <Typography component="span" title={`/${c.name}`} sx={{ fontFamily: fontMono, fontSize: fontSizes.base, fontWeight: fontWeights.semibold, flexShrink: 0.3, maxWidth: '40%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>/{c.name}</Typography>
                    {c.hint && <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ flexShrink: 2, minWidth: 0 }}>{c.hint}</Typography>}
                    <Typography component="span" variant="body2" color="text.secondary" noWrap sx={{ ml: 'auto', textAlign: 'right', flex: '1 1 0', minWidth: '10ch' }}>{c.description}</Typography>
                    <Typography component="span" variant="caption" color="text.disabled" sx={{ flex: `0 0 ${SOURCE_COL}`, textAlign: 'right' }}>{c.source}</Typography>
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
                <Typography component="span" variant="caption" sx={{ fontFamily: fontMono, fontWeight: fontWeights.semibold, color: 'text.secondary', whiteSpace: 'nowrap' }}>
                    {t('btwLabel')}
                </Typography>
                {btw.kind !== 'hint' && (
                    <Typography component="span" variant="caption" color="text.secondary" noWrap sx={{ minWidth: 0, flex: 1 }}>
                        {btw.question}
                    </Typography>
                )}
                {btw.kind === 'answer' && btw.question_id && btwAction?.(btw.question_id)}
                <IconButton size="small" onClick={closeBtw} aria-label={t('btwClose')} sx={{ p: iconButtonPadding.inline, ml: 'auto' }}>
                    <Close sx={{ fontSize: iconSize.sm }} />
                </IconButton>
            </Box>
            {btw.kind === 'hint' && (
                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>{t('btwEmpty')}</Typography>
            )}
            {btw.kind === 'loading' && (
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mt: 0.5 }}>
                    <CircularProgress size={composerTokens.spinner.inline} />
                    <Typography variant="body2" color="text.secondary">{t('btwAsking')}</Typography>
                    <Button size="small" color="inherit" onClick={closeBtw} sx={{ ml: 'auto', color: 'text.secondary' }}>{t('btwCancel')}</Button>
                </Box>
            )}
            {btw.kind === 'answer' && (
                <>
                    <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{btw.answer}</Typography>
                    {btw.answer_id && btwAction?.(btw.answer_id)}
                    {btw.synthetic && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>{t('btwSynthetic')}</Typography>}
                </>
            )}
            {btw.kind === 'error' && (
                <Typography variant="body2" color="error" role="alert" sx={{ mt: 0.5, whiteSpace: 'pre-wrap' }}>{btw.message}</Typography>
            )}
        </Paper>
    );

    return (
        <Box className={className} sx={{ position: 'relative' }}>
        {slashMenu}
        {plusMenuNode}
        {btwCard}
        <Paper
            variant="outlined"
            className="composer-card"
            sx={{
                borderRadius: radius.card,
                px: inline ? 1.5 : 2,
                pt: inline ? 0.75 : 1.25,
                pb: 0.75,
                bgcolor: 'background.paper',
                boxShadow: elevation.faint,
                transition: transitions({ fast: ['border-color'], base: ['box-shadow'] }),
                '&:focus-within': { borderColor: 'primary.main', boxShadow: (theme) => `0 0 0 ${composerTokens.focusRing}px ${theme.palette.action.selected}` },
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
                    {contextLabel ?? t('settings', { defaultValue: 'Session settings' })}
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
                        aria-label={t('suggestionUse', { text: suggested })}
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
                            {hint && <Typography variant="caption" color="text.secondary">{t('keys')}</Typography>}
                        </Box>
                        {toolbarEnd}
                        {sendButton}
                        {modeButton}
                        {stopButton}
                    </Box>
                </>
            )}
        </Paper>
        {threadLayout && (modelSlot || leftSlot) && (
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.5, mt: 0.75, px: 2, minWidth: 0 }}>
                {modelSlot}
                {leftSlot}
            </Box>
        )}
        </Box>
    );
}

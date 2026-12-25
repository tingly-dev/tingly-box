import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
    Alert,
    Box,
    Button,
    CircularProgress,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    FormControl,
    IconButton,
    InputLabel,
    ListItemText,
    Menu,
    MenuItem,
    Select,
    Skeleton,
    Stack,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import type { Rule } from '@/features/routing/RoutingGraphTypes';
import UnifiedCard from '@/components/UnifiedCard';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { AutoAwesome, Close, DeleteOutline, Description, Edit, OpenInFull, Palette, tablerMui } from '@/components/icons';
import { IconTextPlus, IconWriting } from '@tabler/icons-react';
import { fetchBlob } from '@tingly/vision';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { api } from '@/services/api';
import { downloadImage, slugify } from '@/utils/download';
import { isPromptFile, partitionDroppedFiles, readPromptFile } from '@/features/image/utils/promptFile';
import ImageSliceDialog from './ImageSliceDialog';
import ImageGenGalleryDialog from './ImageGenGalleryDialog';
import ImageGenLightbox from './ImageGenLightbox';
import ImageGenResultsPanel from './ImageGenResultsPanel';
import { MAX_EDIT_REFERENCE_IMAGES, ReferenceImagesRow } from './ImageGenReferenceImages';
import { useImageGenRefs } from './useImageGenRefs';
import { useImageGenRuns } from './useImageGenRuns';
import { useImageGenLightbox } from './useImageGenLightbox';
import { downloadStem, formatBytes, runImage } from './imageGenSession';
import ImageModelPicker from './ImageModelPicker';
import { ImageOutputControls } from './ImageOutputControls';
import { imageModelOptions } from './imageModelRules';
import MaskEditorDialog from './MaskEditorDialog';
import SketchCanvasDialog from './SketchCanvasDialog';
import { createImageProfile, removeImageProfile, updateImageProfile } from '@/features/image/imageProfileStore';
import { DEFAULT_DRAWING_ID, newPromptId, type ImageProfile, type ProfilePrompt } from '@/features/image/imageProfileTypes';
import { PromptEditorCopyButton, PromptEditorField, PromptPanelField } from './PromptFields';
import { usePromptFilled, usePromptStore } from './usePromptStore';
import ProfilePromptTabs from '@/features/image/profiles/ProfilePromptTabs';
import { deriveLabel } from '@/features/image/profiles/promptLabel';
import { dropProfileSession } from './useImageGenRuns';
import AssetPickerDialog from '@/features/image/library/AssetPickerDialog';
import { readClipboardImages } from './clipboardImages';
import { useSnippets } from '@/features/image/library/assetStore';
import type { ImageAsset } from '@/features/image/library/assetTypes';
import type { ReferenceImage } from './ImageGenReferenceImages';
import { PromptAssistant } from '@/features/image/prompt/PromptAssistant';
import BatchDialog from './BatchDialog';
import { fontSizes } from '@tingly/ui/theme/fonts';

const TextPlus = tablerMui(IconTextPlus);
const Writing = tablerMui(IconWriting);
const IMAGE_SIZE_PRESETS = [
    '256x256', '512x512', '1024x1024', '1024x1792',
    '1792x1024', '1024x1536', '1536x1024', 'auto',
];
import type {
    GenerationRun,
    ImageReasoningEffort,
    ImportedImage,
    NativeImageOutput,
    Quality,
    SelectedImage,
} from '@/features/image/ImageGenPlayground.types';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { IMAGE_PROFILE_INTRO_SEEN_KEY } from '@/utils/onboardingFlags';

// The results strip is "what's happening right now", not a scrollback buffer —
// dragging through dozens of past generations to find one belongs in the
// overview (searchable, grid, newest first), not here. Capping the strip to
// its most recent items and handing off anything older to a single "open the
// overview" tile keeps the strip a status readout instead of a second archive.
// The prompt field fills whatever height its column has left (see the comment
// at its use).
const PROMPT_FIELD_SX = {
    flex: { lg: 1 },
    minHeight: 0,
    display: 'flex',
    '& .MuiInputBase-root': {
        flex: 1,
        minHeight: 0,
        alignItems: 'flex-start',
    },
    // The textarea autosizes to its content with an inline
    // height; inside a fixed-height column it has to be the
    // flex item that shrinks and scrolls instead, or it is
    // painted straight past the outline.
    '& textarea.MuiInputBase-input': {
        flex: 1,
        alignSelf: 'stretch',
        height: { lg: 'auto !important' },
        minHeight: 0,
        boxSizing: 'border-box',
        overflowY: 'auto !important',
        overscrollBehavior: 'contain',
        resize: 'none',
        scrollbarWidth: 'thin',
    },
} as const;

// The prompts with `text` folded into prompt `id`; the same array back when nothing changed.
const withText = (prompts: ProfilePrompt[], id: string, text: string) => (
    prompts.some((item) => item.id === id && item.text !== text)
        ? prompts.map((item) => (item.id === id ? { ...item, text } : item))
        : prompts
);

// Pause after the last keystroke before the prompt is saved into the profile.
const PROMPT_SAVE_DELAY_MS = 600;
const HISTORY_STRIP_VISIBLE = 6;

interface ImageGenPlaygroundCardProps {
    rules: Rule[];
    loadingRules: boolean;
    // Reloads the imagegen rules after the model picker adds one.
    onRulesReload: () => Promise<void>;
    showNotification: (message: string, severity: 'success' | 'info' | 'warning' | 'error') => void;
    // Set on a profile's page: the panel starts from the profile, and edits
    // to its references and settings save back to it.
    profile?: ImageProfile;
}

const ImageGenPlaygroundCard: React.FC<ImageGenPlaygroundCardProps> = ({
    rules,
    loadingRules,
    onRulesReload,
    showNotification,
    profile,
}) => {
    const { t } = useTranslation();
    const phone = usePhoneShell();
    const navigate = useNavigate();
    // The picker's order, so the default is the first pair it shows.
    const models = useMemo(() => imageModelOptions(rules).map((option) => option.requestModel), [rules]);

    const [selectedModel, setSelectedModel] = useState(profile?.model ?? '');
    const model = models.includes(selectedModel) ? selectedModel : (models[0] ?? '');
    // The blank workbench also supports groups before its first submission.
    const [profilePrompts, setProfilePrompts] = useState<ProfilePrompt[]>(profile?.prompts ?? [{ id: 'p1', name: '', text: '' }]);
    const [activePromptId, setActivePromptId] = useState(profile?.activePromptId ?? 'p1');
    // The prompt text lives in its own store (usePromptStore.ts): keeping it in
    // this card's state would re-render the whole card on every keystroke.
    const location = useLocation();
    // A prompt handed over by another page (Image to Prompt's "Use in
    // Playground") fills the free-text field; a profile keeps its own.
    const handedPrompt = profile ? undefined : (location.state as { prompt?: string } | null)?.prompt;
    const promptStore = usePromptStore(
        profile?.prompts.find((item) => item.id === profile.activePromptId)?.text ?? handedPrompt ?? '',
    );
    const { set: setPrompt, get: getPrompt } = promptStore;
    // Taken once: a reload should not put it back over what was typed since.
    useEffect(() => {
        if (handedPrompt !== undefined) navigate(location.pathname, { replace: true, state: null });
    }, [handedPrompt, location.pathname, navigate]);
    const hasPrompt = usePromptFilled(promptStore);
    // The prompt in a dialog-sized editor: the panel's field is one column of a
    // fixed-height panel, which is the wrong place to read or rework a long one.
    const [assistant, setAssistant] = useState<{ picture?: { src: string; name: string } } | null>(null);
    const [batch, setBatch] = useState<ProfilePrompt[] | null>(null);
    const [promptEditorOpen, setPromptEditorOpen] = useState(false);
    const [size, setSize] = useState(profile?.size ?? 'auto');
    const [customSizeOpen, setCustomSizeOpen] = useState(false);
    const [customWidth, setCustomWidth] = useState('');
    const [customHeight, setCustomHeight] = useState('');
    const [customSizeError, setCustomSizeError] = useState(false);
    const [quality, setQuality] = useState<Quality>(profile?.quality ?? 'auto');
    const [reasoningEffort, setReasoningEffort] = useState<ImageReasoningEffort>(profile?.reasoningEffort ?? 'auto');
    const [output, setOutput] = useState<NativeImageOutput | undefined>(profile?.output);
    const [count, setCount] = useState(profile?.count ?? 1);
    // Where generated images land on disk — read-only, shown so the user can
    // navigate there themselves; this page never opens it for them.
    const [outputDir, setOutputDir] = useState('');
    useEffect(() => {
        let cancelled = false;
        void api.getImageGenInfo().then((result) => {
            if (!cancelled && result?.success) setOutputDir(result.output_dir ?? '');
        });
        return () => { cancelled = true; };
    }, []);

    const {
        history,
        runs,
        imported,
        pendingCount,
        historyTrackRef,
        clearSession,
        copyRunToProfile,
        runGeneration,
        handleCancelRun,
        handleRetry,
        runSourcesToReferences,
        handleImportImages: importImages,
        removeRun,
        removeImport,
    } = useImageGenRuns(showNotification, profile?.id);
    const {
        referenceImages,
        setReferenceImages,
        draggingReference,
        setDraggingReference,
        dragOverReference,
        setDragOverReference,
        handleAddReferenceImages,
        handleRemoveReferenceImage,
        handleReorderReference,
        handleReferenceKeyDown,
        handleUseAsReference,
        sketchTarget,
        setSketchTarget,
        handleOpenSketch,
        handleSketchSubmit,
        sketchInitial,
        hasSketchReference,
        maskTarget,
        setMaskTarget,
        handleMaskSubmit,
        handleRemoveMask,
        maskInitial,
        maskedReference,
        hasMaskedReference,
    } = useImageGenRefs({ showNotification, size, initialReferences: profile?.refs });
    // A brought-in image is a first-class image on this panel, not just a
    // request parameter: it opens in the same lightbox as a result, with the
    // same download and slicing tools. Its header names the file and its real
    // pixel size, since there is no prompt or model behind it.
    const referenceSelection = useCallback((index: number): SelectedImage | null => {
        const ref = referenceImages[index];
        if (!ref) return null;
        const dimensions = ref.width && ref.height ? `${ref.width}×${ref.height} px` : '';
        const kilobytes = `${Math.max(1, Math.round(ref.file.size / 1024))} KB`;
        return {
            src: ref.previewUrl,
            prompt: '',
            model: '',
            size: '',
            quality: 'auto',
            index,
            kind: 'reference',
            label: ref.source === 'sketch'
                ? t('playground.sketch.title', { defaultValue: 'Sketch' })
                : ref.file.name,
            caption: [dimensions, kilobytes].filter(Boolean).join(' · '),
            ...(ref.mask ? { maskSrc: ref.mask.previewUrl } : {}),
        };
    }, [referenceImages, t]);
    const lightboxReferences = useMemo(() => ({
        srcs: referenceImages.map((ref) => ref.previewUrl),
        select: referenceSelection,
    }), [referenceImages, referenceSelection]);
    const {
        selectedImage,
        setSelectedImage,
        lightboxRun,
        lightboxFilm,
        showLightboxFrame,
        handleLightboxKeyDown,
    } = useImageGenLightbox(runs, lightboxReferences);

    // Reusing a run refills this panel; on a narrow layout it sits above the
    // results strip and off-screen, so the refilled form is scrolled back
    // into view instead of leaving the user to wonder where the request went.
    const controlsPanelRef = useRef<HTMLDivElement>(null);
    const promptFileInputRef = useRef<HTMLInputElement>(null);
    const { copied: promptCopied, copy: copyPrompt } = useCopyFeedback();

    const handleOpenImport = useCallback((item: ImportedImage) => {
        setSelectedImage({
            src: item.src,
            prompt: '',
            model: '',
            size: '',
            quality: 'auto',
            index: 0,
            kind: 'import',
            label: item.name,
            caption: [
                item.width && item.height ? `${item.width}×${item.height} px` : '',
                formatBytes(item.bytes),
            ].filter(Boolean).join(' · '),
        });
    }, [setSelectedImage]);

    // Deleting is one-way — the image leaves the session for good — so every
    // path into it (the strip's own button, the gallery tile's button) goes
    // through the same confirm below rather than firing immediately.
    const [pendingRemoval, setPendingRemoval] = useState<{ kind: 'run' | 'import'; id: string } | null>(null);
    // The overview: the strip answers "what is happening now", this answers
    // "where is the one I made twenty images ago" without dragging a scrollbar.
    const [galleryOpen, setGalleryOpen] = useState(false);
    const [sliceTarget, setSliceTarget] = useState<SelectedImage | null>(null);

    const handleRemoveImport = useCallback((id: string) => {
        setPendingRemoval({ kind: 'import', id });
    }, []);

    // A text file — .txt, .md, a JSON or YAML template — is a prompt kept
    // outside the browser, and it opens as the prompt wherever on the panel
    // it lands: the prompt field, the reference row, the results panel, the
    // clipboard. It replaces what is in the field: the file *is* the prompt,
    // and appending to whatever was typed would hand back a mess to clean.
    const handleOpenPromptFile = useCallback(async (file: File) => {
        const result = await readPromptFile(file);
        if (result.ok) {
            setPrompt(result.text);
            showNotification(t('playground.promptLoaded', { defaultValue: 'Prompt loaded from {{name}}', name: result.name }), 'success');
            return;
        }
        const messages = {
            'too-large': t('playground.promptFileTooLarge', { defaultValue: '{{name}} is too large to be a prompt', name: result.name }),
            empty: t('playground.promptFileEmpty', { defaultValue: '{{name}} has no text in it', name: result.name }),
            unreadable: t('playground.promptFileUnreadable', { defaultValue: 'Could not read {{name}}', name: result.name }),
        } as const;
        showNotification(messages[result.reason], 'warning');
    }, [showNotification, t]);

    // Routes a drop by what was dropped: a text file becomes the prompt, the
    // images go wherever this drop target sends images.
    const handleDroppedFiles = useCallback(async (files: FileList | File[], onImages: (images: File[]) => void) => {
        const { prompt: promptFile, images } = partitionDroppedFiles(files);
        if (promptFile) await handleOpenPromptFile(promptFile);
        if (images.length > 0) onImages(images);
    }, [handleOpenPromptFile]);

    // Pasting an image anywhere on the panel adds it as a reference — the
    // user doesn't have to find the dropzone first; a pasted text *file*
    // opens as the prompt. A paste with no file (plain text into the prompt
    // field) is left alone. Scoped to this card's own DOM subtree via the
    // React synthetic paste event, not a window-level listener.
    const handlePaste = useCallback((event: React.ClipboardEvent) => {
        const items = event.clipboardData?.items;
        if (!items) return;
        const files = Array.from(items)
            .filter((item) => item.kind === 'file')
            .map((item) => item.getAsFile())
            .filter((file): file is File => file !== null);
        const promptFile = files.find(isPromptFile);
        const imageFiles = files.filter((file) => file.type.startsWith('image/'));
        if (!promptFile && imageFiles.length === 0) return;
        event.preventDefault();
        if (promptFile) void handleOpenPromptFile(promptFile);
        if (imageFiles.length > 0) void handleAddReferenceImages(imageFiles);
    }, [handleAddReferenceImages, handleOpenPromptFile]);

    const handleOpenReference = useCallback((index: number) => {
        const image = referenceSelection(index);
        if (image) setSelectedImage(image);
    }, [referenceSelection, setSelectedImage]);

    // Hands the finished pixels over, not a notification that they exist.
    const handleDownload = useCallback(async (image: SelectedImage) => {
        try {
            await downloadImage(image.src, downloadStem(image, slugify));
        } catch {
            showNotification(
                t('playground.downloadFailed', { defaultValue: 'Could not download this image' }),
                'error',
            );
        }
    }, [showNotification, t]);

    const profileId = profile?.id;
    const reserved = profileId === DEFAULT_DRAWING_ID;
    // The field edits the active saved prompt in place. Typing must stay cheap:
    // keystrokes only touch the prompt store; the text is copied into the saved
    // list (which re-renders the tabs and rewrites the profile store) after a
    // pause, and right away when switching tabs or leaving the page.
    const latest = useRef({ prompts: profilePrompts, activePromptId });
    latest.current = { prompts: profilePrompts, activePromptId };
    // The saved list with the field's current text folded into the active prompt.
    const syncedPrompts = useCallback(
        () => withText(latest.current.prompts, latest.current.activePromptId, promptStore.get()),
        [promptStore],
    );
    // Tab actions load another prompt's text into the field. That is not an
    // edit: it must not schedule a save under the id that is still active (the
    // state update has not rendered yet), which would write the new tab's text
    // over the old tab's.
    const saveTimer = useRef<number | undefined>(undefined);
    const loadingPrompt = useRef(false);
    const loadPrompt = useCallback((text: string) => {
        window.clearTimeout(saveTimer.current);
        loadingPrompt.current = true;
        try { promptStore.set(text); } finally { loadingPrompt.current = false; }
    }, [promptStore]);
    useEffect(() => {
        if (!profileId) return;
        const unsubscribe = promptStore.subscribe(() => {
            if (loadingPrompt.current) return;
            // The id the text was typed under, not whichever is active when the timer fires.
            const id = latest.current.activePromptId;
            window.clearTimeout(saveTimer.current);
            saveTimer.current = window.setTimeout(() => {
                setProfilePrompts((current) => withText(current, id, promptStore.get()));
            }, PROMPT_SAVE_DELAY_MS);
        });
        return () => {
            unsubscribe();
            window.clearTimeout(saveTimer.current);
        };
    }, [profileId, promptStore]);
    // Leaving inside the delay — a route change or a reload — must not lose the last words.
    useEffect(() => {
        if (!profileId) return;
        const flush = () => {
            const next = syncedPrompts();
            if (next !== latest.current.prompts) updateImageProfile(profileId, { prompts: next });
        };
        window.addEventListener('pagehide', flush);
        return () => {
            window.removeEventListener('pagehide', flush);
            flush();
        };
    }, [profileId, syncedPrompts]);
    useEffect(() => {
        if (!profileId) return;
        updateImageProfile(profileId, {
            refs: referenceImages,
            prompts: profilePrompts,
            activePromptId,
            model: selectedModel,
            size,
            quality,
            reasoningEffort,
            count,
            output,
        });
    }, [activePromptId, count, output, profileId, profilePrompts, quality, reasoningEffort, referenceImages, selectedModel, size]);

    // Stable identities (they read through `latest`), so the memoised tab row
    // is not re-rendered by every keystroke in the prompt field.
    const tabActions = useMemo(() => ({
        select: (id: string) => {
            const { activePromptId: current } = latest.current;
            if (id === current) return;
            const synced = syncedPrompts();
            setProfilePrompts(synced);
            setActivePromptId(id);
            loadPrompt(synced.find((item) => item.id === id)?.text ?? '');
        },
        add: (text = '') => {
            const id = newPromptId();
            // Read before the field is cleared below.
            const synced = syncedPrompts();
            setProfilePrompts([...synced, { id, name: '', text }]);
            setActivePromptId(id);
            loadPrompt(text);
        },
        remove: (id: string) => {
            const { prompts, activePromptId: current } = latest.current;
            const index = prompts.findIndex((item) => item.id === id);
            if (index === -1 || prompts.length < 2) return;
            const remaining = syncedPrompts().filter((item) => item.id !== id);
            setProfilePrompts(remaining);
            if (id === current) {
                // The neighbour takes its place, as closing a tab would.
                const next = remaining[Math.min(index, remaining.length - 1)];
                setActivePromptId(next.id);
                loadPrompt(next.text);
            }
        },
        rename: (id: string, name: string) => setProfilePrompts((current) => current.map((item) => (item.id === id ? { ...item, name } : item))),
    }), [loadPrompt, syncedPrompts]);

    const canSubmit = hasPrompt && Boolean(model);

    const saveDrawing = useCallback(() => {
        const prompts = syncedPrompts();
        const firstText = getPrompt().trim() || prompts.find(item => item.text.trim())?.text || '';
        const created = createImageProfile({
            name: deriveLabel(firstText, 12) || t('imageProfile.untitled'),
            refs: referenceImages, prompts, activePromptId, model, size, quality, reasoningEffort, count, output,
        });
        navigate(`/image/profile/${created.id}`);
        return created.id;
    }, [activePromptId, count, output, getPrompt, model, navigate, quality, reasoningEffort, referenceImages, size, syncedPrompts, t]);

    const handleImportImages = useCallback((files: FileList | File[]) => {
        if (!Array.from(files).some(file => file.type.startsWith('image/'))) return;
        return importImages(files, profileId ?? saveDrawing());
    }, [importImages, profileId, saveDrawing]);

    // The click-shaped twin of Ctrl+V, aimed at the results panel.
    const handleImportFromClipboard = useCallback(async () => {
        const nothingPasted = () => showNotification(
            t('playground.pasteHint', { defaultValue: 'Copy an image first, then press Ctrl+V / ⌘V here' }),
            'info',
        );
        const files = await readClipboardImages();
        if (files.length === 0) {
            nothingPasted();
            return;
        }
        await handleImportImages(files);
    }, [handleImportImages, showNotification, t]);

    const generate = useCallback((groups: ProfilePrompt[]) => {
        if (!model || !groups.length) return;
        const drawingId = profileId ?? saveDrawing();
        const prompts = syncedPrompts();
        for (const group of groups) {
            const n = prompts.findIndex(item => item.id === group.id) + 1;
            void runGeneration({
                prompt: group.text.trim(), promptId: group.id,
                promptName: group.name || t('imageProfile.promptN', { n }),
                model, size, quality, reasoningEffort, count, output, sources: referenceImages,
            }, drawingId);
        }
    }, [count, model, output, profileId, quality, reasoningEffort, referenceImages, runGeneration, saveDrawing, size, syncedPrompts, t]);

    const handleSubmit = useCallback(() => {
        if (canSubmit) generate(syncedPrompts().filter(item => item.id === activePromptId));
    }, [activePromptId, canSubmit, generate, syncedPrompts]);

    // ⌘/Ctrl+Enter from the prompt — in the panel or in the larger editor —
    // is the keyboard's Generate button.
    const handlePromptKeyDown = useCallback((event: React.KeyboardEvent) => {
        if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
            event.preventDefault();
            void handleSubmit();
        }
    }, [handleSubmit]);

    // Re-entry, not just retry: puts a run's entire request back into the
    // panel — prompt, model, size, quality, count and the images it was built
    // from — so the next attempt starts from what was asked and can be edited
    // first. "Done" is a state, not a lock (.design/ux-principles.md §10).
    const handleReuseRun = useCallback(async (run: GenerationRun) => {
        try {
            const sources = await runSourcesToReferences(run);
            setPrompt(run.prompt);
            setSelectedModel(run.model);
            setSize(run.size);
            setQuality(run.quality);
            setReasoningEffort(run.reasoningEffort ?? 'auto');
            setCount(run.count ?? 1);
            setOutput(run.output);
            setReferenceImages(sources.slice(0, MAX_EDIT_REFERENCE_IMAGES));
            controlsPanelRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
            // A model that no longer has a rule can't be silently swapped for
            // another one: the panel says so rather than generating with a
            // model the user did not ask for.
            if (run.model && !models.includes(run.model)) {
                showNotification(
                    t('playground.reuse.modelMissing', {
                        defaultValue: '{{model}} is no longer available — pick a model before generating',
                        model: run.model,
                    }),
                    'warning',
                );
                return;
            }
            showNotification(
                t('playground.reuse.loaded', { defaultValue: 'Request loaded into the panel — edit it and generate again' }),
                'success',
            );
        } catch {
            showNotification(t('playground.reuse.failed', { defaultValue: 'Could not load this request' }), 'error');
        }
    }, [models, runSourcesToReferences, setReferenceImages, showNotification, t]);

    // Opens one of a run's source images in the same lightbox its outputs use.
    const handleOpenRunSource = useCallback((run: GenerationRun, index: number) => {
        const src = run.sourceImages?.[index];
        if (src) setSelectedImage(runImage(run, 'source', index, src));
    }, [setSelectedImage]);

    // Empties the session in one move — the counterpart of a session that now
    // survives a reload: without this, a playground with forty images can only
    // be emptied one tile at a time. Only the in-memory/IndexedDB session goes;
    // the files the gateway wrote to the output folder are not this panel's to
    // delete, and the confirm says so.
    const handleClearSession = useCallback(() => {
        clearSession();
        setSelectedImage(null);
        setGalleryOpen(false);
    }, [clearSession, setSelectedImage]);

    const handleRemoveRun = useCallback((id: string) => {
        setPendingRemoval({ kind: 'run', id });
    }, []);

    const pendingImport = pendingRemoval?.kind === 'import'
        ? imported.find((item) => item.id === pendingRemoval.id)
        : undefined;

    const handleConfirmRemoval = useCallback(() => {
        if (!pendingRemoval) return;
        if (pendingRemoval.kind === 'run') removeRun(pendingRemoval.id);
        else removeImport(pendingRemoval.id);
        setPendingRemoval(null);
    }, [pendingRemoval, removeImport, removeRun]);

    const reuseLabel = t('playground.reuse.action', { defaultValue: 'Edit this request' });
    const copyPromptLabel = t('playground.copyPrompt', { defaultValue: 'Copy prompt' });
    const promptCopiedLabel = t('playground.promptCopied', { defaultValue: 'Copied' });

    // One timeline for the results panel: images brought in to work on and
    // images the model produced, in the order they arrived. Two lists would
    // make "where did my image go" a question the user has to ask.
    const timeline = useMemo(() => ([
        ...imported.map((item) => ({ kind: 'import' as const, at: item.createdAt, item })),
        ...runs.map((run) => ({ kind: 'run' as const, at: run.createdAt ?? 0, run })),
    ].sort((a, b) => a.at - b.at)), [imported, runs]);

    // The strip only ever shows the tail (oldest-to-newest, so the newest —
    // what the user just did — is the one nearest the "Generate" button it
    // came from). Everything older collapses into the "view all" tile at the
    // far end instead of staying draggable here.
    const visibleTimeline = useMemo(
        () => (timeline.length > HISTORY_STRIP_VISIBLE ? timeline.slice(-HISTORY_STRIP_VISIBLE) : timeline),
        [timeline],
    );
    const olderTimelineCount = timeline.length - visibleTimeline.length;

    // A profile says once what it is, the first time someone lands on one.
    const [profileIntroSeen, setProfileIntroSeen] = useState(() => {
        try { return localStorage.getItem(IMAGE_PROFILE_INTRO_SEEN_KEY) === '1'; } catch { return false; }
    });
    const showProfileIntro = Boolean(profile) && !profileIntroSeen;
    const dismissProfileIntro = () => {
        setProfileIntroSeen(true);
        try { localStorage.setItem(IMAGE_PROFILE_INTRO_SEEN_KEY, '1'); } catch { /* still hidden for this visit */ }
    };
    const [renaming, setRenaming] = useState(Boolean((location.state as { rename?: boolean } | null)?.rename));
    const [nameDraft, setNameDraft] = useState(profile?.name ?? '');
    const [confirmDeleteProfile, setConfirmDeleteProfile] = useState(false);
    const commitRename = () => {
        setRenaming(false);
        const name = nameDraft.trim();
        if (profileId && name) updateImageProfile(profileId, { name });
        else setNameDraft(profile?.name ?? '');
    };

    const canSaveAsProfile = referenceImages.length > 0 || hasPrompt || profilePrompts.some(item => item.id !== activePromptId && item.text.trim());

    // The other way: keep a run that worked. Its request becomes the profile
    // (references, prompt, model, settings — what "Edit this request" puts
    // back), and the run itself goes along so the new page opens on it.
    const handleSaveRunAsProfile = async (run: GenerationRun) => {
        try {
            const sources = await runSourcesToReferences(run);
            const created = createImageProfile({
                name: deriveLabel(run.prompt, 12) || t('imageProfile.untitled', { defaultValue: 'Untitled profile' }),
                refs: sources.slice(0, MAX_EDIT_REFERENCE_IMAGES),
                prompts: [{ id: 'p1', name: '', text: run.prompt.trim() }],
                activePromptId: 'p1',
                model: run.model,
                size: run.size,
                quality: run.quality,
                reasoningEffort: run.reasoningEffort ?? 'auto',
                count: run.count ?? 1,
                output: run.output,
            });
            copyRunToProfile(run, created.id);
            navigate(`/image/profile/${created.id}`, { state: { rename: true } });
        } catch {
            showNotification(t('imageProfile.saveRunFailed', { defaultValue: 'Could not save this request as a profile' }), 'error');
        }
    };

    // Library: picking kept images as references, and inserting snippets.
    const [libraryPickerOpen, setLibraryPickerOpen] = useState(false);
    const handlePickFromLibrary = async (assets: ImageAsset[]) => {
        setLibraryPickerOpen(false);
        const refs = await Promise.all(assets.map(async (asset): Promise<ReferenceImage> => {
            const blob = await fetchBlob(asset.src);
            const file = new File([blob], asset.name, { type: blob.type || 'image/png' });
            return {
                file,
                previewUrl: URL.createObjectURL(file),
                source: 'upload',
                width: asset.width,
                height: asset.height,
            };
        }));
        setReferenceImages((current) => [...current, ...refs].slice(0, MAX_EDIT_REFERENCE_IMAGES));
    };
    const snippets = useSnippets();
    const promptInputRef = useRef<HTMLTextAreaElement>(null);
    const [snippetAnchor, setSnippetAnchor] = useState<HTMLElement | null>(null);
    const insertSnippet = (text: string) => {
        setSnippetAnchor(null);
        const input = promptInputRef.current;
        const prompt = getPrompt();
        const start = input?.selectionStart ?? prompt.length;
        const end = input?.selectionEnd ?? prompt.length;
        const before = prompt.slice(0, start);
        // Joined like a clause, not glued to the previous word.
        const joiner = before && !/[\s，。,.；;：:]$/.test(before) ? '，' : '';
        const next = `${before}${joiner}${text}${prompt.slice(end)}`;
        setPrompt(next);
        requestAnimationFrame(() => {
            if (!input) return;
            input.focus();
            const caret = before.length + joiner.length + text.length;
            input.setSelectionRange(caret, caret);
        });
    };

    const noModels = models.length === 0;
    // On lg the playground is a full-height workbench (the page gives it the
    // viewport): both panels fill the grid row, so they stay aligned without a
    // shared height constant, and extra screen height goes to the prompt on
    // the left and to bigger result cards on the right.
    const desktopPanelHeight = '100%';

    return (
        <>
            <UnifiedCard
                size="full"
                titleHeadingLevel={1}
                // Clip, not hidden: a hidden card is a scroll container, and the
                // phone's sticky Generate would stick to the card, not the screen.
                sx={{ height: { lg: '100%' }, ...(phone && { overflow: 'clip' }) }}
                title={profile ? (
                    reserved ? profile.name : renaming ? (
                        <TextField
                            autoFocus
                            size="small"
                            value={nameDraft}
                            onChange={(event) => setNameDraft(event.target.value)}
                            onBlur={commitRename}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter') commitRename();
                                if (event.key === 'Escape') { setNameDraft(profile.name); setRenaming(false); }
                            }}
                            onFocus={(event) => event.target.select()}
                            slotProps={{ htmlInput: { 'aria-label': t('imageProfile.name', { defaultValue: 'Profile name' }) } }}
                            sx={{ width: 320, '& input': { fontSize: fontSizes.heading, fontWeight: 600, py: 0.5 } }}
                        />
                    ) : (
                        <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
                            <span>{profile.name}</span>
                            <Tooltip title={t('imageProfile.rename', { defaultValue: 'Rename' })}>
                                <IconButton size="small" onClick={() => { setNameDraft(profile.name); setRenaming(true); }} aria-label={t('imageProfile.rename', { defaultValue: 'Rename' })}>
                                    <Edit sx={{ fontSize: 18 }} />
                                </IconButton>
                            </Tooltip>
                        </Stack>
                    )
                ) : t('imageProfile.new')}
                rightAction={(
                    // Same shape as the Agent pages' header: small outlined
                    // buttons with an icon and a word, never a bare icon.
                    <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
                        {reserved ? null : profile ? (
                            <Button
                                variant="outlined"
                                color="error"
                                size="small"
                                startIcon={<DeleteOutline />}
                                onClick={() => setConfirmDeleteProfile(true)}
                            >
                                {t('imageProfile.delete', { defaultValue: 'Delete profile' })}
                            </Button>
                        ) : canSaveAsProfile && (
                            // Only once there is something to keep: a grey
                            // button that can't say why it is grey is noise.
                            <Tooltip title={t('imageProfile.saveAsHint', { defaultValue: 'Keep these references, prompt and settings as a profile with its own page' })}>
                                <Button variant="outlined" size="small" startIcon={<Palette />} onClick={saveDrawing}>
                                    {t('imageProfile.draft')}
                                </Button>
                            </Tooltip>
                        )}
                    </Stack>
                )}
                // The output folder sits under the results it is about
                // (ImageGenResultsPanel), not in the page's headline.
                subtitle={history === 'failed' ? (
                    <Alert severity="warning">{t('imageProfile.readFailed')}</Alert>
                ) : showProfileIntro ? (
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', color: 'text.primary' }}>
                        <Box component="span">
                            {t('imageProfile.intro', { defaultValue: 'A profile keeps its references, prompts and settings. Changes save as you go.' })}
                        </Box>
                        <Button size="small" onClick={dismissProfileIntro} sx={{ minWidth: 0, py: 0 }}>
                            {t('imageProfile.introDismiss', { defaultValue: 'Got it' })}
                        </Button>
                    </Stack>
                ) : !profile ? t('imageProfile.newHint') : undefined}
            >
                <Box
                    onPaste={handlePaste}
                    sx={{
                        display: 'grid',
                        // Controls are a fixed-width tool column; the results get
                        // every remaining pixel, since that is what the user looks at.
                        gridTemplateColumns: { xs: '1fr', lg: 'minmax(360px, 420px) minmax(0, 1fr)' },
                        gridTemplateRows: { lg: 'minmax(0, 1fr)' },
                        height: { lg: '100%' },
                        gap: 3,
                        // Both desktop panels fill the row (desktopPanelHeight). Do
                        // not introduce panel-specific desktop heights: generated
                        // image content otherwise makes the two sides drift apart.
                        alignItems: 'stretch',
                    }}
                >
                    <Stack
                        ref={controlsPanelRef}
                        data-testid="imagegen-controls-panel"
                        spacing={2}
                        sx={{
                            minWidth: 0,
                            height: { xs: 'auto', lg: desktopPanelHeight },
                        }}
                    >
                        {/* Reference images are optional input, not a mode. Empty, the
                            row is a one-line invitation; with images it grows into a
                            thumbnail strip. Either way the request below adapts. */}
                        <ReferenceImagesRow
                            referenceImages={referenceImages}
                            onDropFiles={handleDroppedFiles}
                            onAddReferenceImages={(files) => { void handleAddReferenceImages(files); }}
                            onOpenPromptFile={(file) => { void handleOpenPromptFile(file); }}
                            promptFileInputRef={promptFileInputRef}
                            onOpenReference={handleOpenReference}
                            onEditSketch={handleOpenSketch}
                            onPickFromLibrary={() => setLibraryPickerOpen(true)}
                            onEditMask={setMaskTarget}
                            onRemoveReference={handleRemoveReferenceImage}
                            onReorder={handleReorderReference}
                            onMoveByKey={handleReferenceKeyDown}
                            draggingReference={draggingReference}
                            dragOverReference={dragOverReference}
                            onDragStart={setDraggingReference}
                            onDragEnd={() => { setDraggingReference(null); setDragOverReference(null); }}
                            onDragEnter={setDragOverReference}
                            onDragLeave={(index) => setDragOverReference((current) => (current === index ? null : current))}
                        />

                        {/* While the rules load the picker would flash "Choose a
                            model to start"; hold its place instead. */}
                        {loadingRules ? (
                            <Skeleton variant="rounded" height={40} />
                        ) : (
                            <ImageModelPicker
                                rules={rules}
                                value={model}
                                onChange={setSelectedModel}
                                onRulesReload={onRulesReload}
                                showNotification={showNotification}
                            />
                        )}

                        {/* The field takes whatever height the column has left and
                            scrolls inside its own outline — a fixed row count in a
                            height-constrained column is how text ends up painted
                            past the border. */}
                        <Stack spacing={0.75}>
                            <Stack direction="row" sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                                <Button size="small" startIcon={<Writing />} onClick={() => setAssistant({})}>{t('imageProfile.assistant')}</Button>
                                <Button size="small" disabled={!hasPrompt} onClick={() => tabActions.add(getPrompt())}>{t('imageProfile.duplicate')}</Button>
                                {profilePrompts.length > 1 && (
                                    <Button size="small" disabled={!model} onClick={() => setBatch(syncedPrompts())}>{t('imageProfile.batch')}</Button>
                                )}
                            </Stack>
                            <ProfilePromptTabs
                                prompts={profilePrompts}
                                activeId={activePromptId}
                                onSelect={tabActions.select}
                                onAdd={() => tabActions.add()}
                                onRename={tabActions.rename}
                                onRemove={tabActions.remove}
                            />
                        </Stack>

                        <PromptPanelField
                            store={promptStore}
                            inputRef={promptInputRef}
                            placeholder={hasMaskedReference
                                ? t('playground.mask.promptPlaceholder', { defaultValue: 'Describe what should appear in the painted area…' })
                                : hasSketchReference
                                ? t('playground.sketch.promptPlaceholder', { defaultValue: 'Describe what this sketch should become…' })
                                : referenceImages.length > 0
                                    ? t('playground.referencePromptPlaceholder', { defaultValue: 'Describe what to make from these images…' })
                                    : t('playground.promptPlaceholder', { defaultValue: 'Describe the image you want to generate…' })}
                            ariaLabel={t('playground.prompt', { defaultValue: 'Prompt' })}
                            disabled={noModels}
                            onKeyDown={handlePromptKeyDown}
                            onDrop={(event) => {
                                event.preventDefault();
                                if (event.dataTransfer.files?.length) {
                                    handleDroppedFiles(event.dataTransfer.files, (images) => { void handleAddReferenceImages(images); });
                                }
                            }}
                            copyLabel={copyPromptLabel}
                            copiedLabel={promptCopiedLabel}
                            sx={PROMPT_FIELD_SX}
                            actions={(
                                <>
                                    <Tooltip title={t('imageLibrary.insertSnippet', { defaultValue: 'Insert a snippet' })}>
                                        <IconButton
                                            size="small"
                                            onClick={(event) => setSnippetAnchor(event.currentTarget)}
                                            aria-label={t('imageLibrary.insertSnippet', { defaultValue: 'Insert a snippet' })}
                                        >
                                            <TextPlus sx={{ fontSize: 16 }} />
                                        </IconButton>
                                    </Tooltip>
                                    <Tooltip title={t('playground.openPromptFile', { defaultValue: 'Open a text file as the prompt' })}>
                                        <IconButton
                                            size="small"
                                            onClick={() => promptFileInputRef.current?.click()}
                                            aria-label={t('playground.openPromptFile', { defaultValue: 'Open a text file as the prompt' })}
                                        >
                                            <Description sx={{ fontSize: 16 }} />
                                        </IconButton>
                                    </Tooltip>
                                    <Tooltip title={t('playground.expandPrompt', { defaultValue: 'Open the prompt in a larger editor' })}>
                                        <IconButton
                                            size="small"
                                            edge="end"
                                            onClick={() => setPromptEditorOpen(true)}
                                            aria-label={t('playground.expandPrompt', { defaultValue: 'Open the prompt in a larger editor' })}
                                        >
                                            <OpenInFull sx={{ fontSize: 16 }} />
                                        </IconButton>
                                    </Tooltip>
                                </>
                            )}
                        />

                        <Box
                            sx={{
                                display: 'grid',
                                gridTemplateColumns: {
                                    xs: 'repeat(2, minmax(0, 1fr))',
                                    sm: output ? 'repeat(2, minmax(0, 1fr)) 72px' : 'repeat(3, minmax(0, 1fr)) 72px',
                                },
                                gap: 1.5,
                            }}
                        >
                            <FormControl size="small">
                                <InputLabel id="image-size-label">
                                    {t('playground.size', { defaultValue: 'Size' })}
                                </InputLabel>
                                <Select
                                    labelId="image-size-label"
                                    label={t('playground.size', { defaultValue: 'Size' })}
                                    value={size}
                                    onChange={(event) => {
                                        if (event.target.value === '__custom__') {
                                            const [width = '', height = ''] = size === 'auto' ? [] : size.split('x');
                                            setCustomWidth(width);
                                            setCustomHeight(height);
                                            setCustomSizeError(false);
                                            setCustomSizeOpen(true);
                                        } else {
                                            setSize(event.target.value);
                                        }
                                    }}
                                >
                                    {IMAGE_SIZE_PRESETS.map((preset) => (
                                        <MenuItem key={preset} value={preset}>{preset}</MenuItem>
                                    ))}
                                    {!IMAGE_SIZE_PRESETS.includes(size) && (
                                        <MenuItem value={size}>{size}</MenuItem>
                                    )}
                                    <MenuItem value="__custom__">
                                        {t('playground.customSize', { defaultValue: 'Custom…' })}
                                    </MenuItem>
                                </Select>
                            </FormControl>
                            <FormControl size="small">
                                <InputLabel id="image-quality-label">
                                    {t('playground.quality', { defaultValue: 'Quality' })}
                                </InputLabel>
                                <Select
                                    labelId="image-quality-label"
                                    label={t('playground.quality', { defaultValue: 'Quality' })}
                                    value={quality}
                                    onChange={(event) => setQuality(event.target.value as Quality)}
                                >
                                    <MenuItem value="auto">auto</MenuItem>
                                    <MenuItem value="low">low</MenuItem>
                                    <MenuItem value="medium">medium</MenuItem>
                                    <MenuItem value="high">high</MenuItem>
                                    <MenuItem value="standard">standard</MenuItem>
                                </Select>
                            </FormControl>
                            {!output && (
                                <FormControl size="small">
                                    <InputLabel id="image-reasoning-effort-label">
                                        {t('playground.reasoningEffort', { defaultValue: 'Thinking effort' })}
                                    </InputLabel>
                                    <Select
                                        labelId="image-reasoning-effort-label"
                                        label={t('playground.reasoningEffort', { defaultValue: 'Thinking effort' })}
                                        value={reasoningEffort}
                                        onChange={(event) => setReasoningEffort(event.target.value as ImageReasoningEffort)}
                                    >
                                        <MenuItem value="auto">auto</MenuItem>
                                        <MenuItem value="low">low</MenuItem>
                                        <MenuItem value="medium">medium</MenuItem>
                                        <MenuItem value="high">high</MenuItem>
                                    </Select>
                                </FormControl>
                            )}
                            <TextField
                                size="small"
                                type="number"
                                label={t('playground.count', { defaultValue: 'N' })}
                                value={count}
                                onChange={(event) => {
                                    const nextCount = Number(event.target.value);
                                    setCount(Number.isFinite(nextCount) && nextCount > 0 ? Math.min(nextCount, 10) : 1);
                                }}
                                slotProps={{ htmlInput: { min: 1, max: 10 } }}
                            />
                        </Box>

                        <ImageOutputControls output={output} onChange={setOutput} />

                        <Tooltip title={t('playground.submitShortcut', { defaultValue: '⌘/Ctrl + Enter to generate' })} placement="top">
                        {/* Phone shell: Generate stays in reach while the form above it scrolls. */}
                        <Box component="span" sx={phone ? { display: 'block', position: 'sticky', bottom: 8, zIndex: 2 } : undefined}>
                        <Button
                            variant="contained"
                            size="large"
                            fullWidth
                            onClick={() => { void handleSubmit(); }}
                            disabled={noModels || !canSubmit}
                            startIcon={pendingCount > 0
                                ? <CircularProgress size={18} color="inherit" />
                                : <AutoAwesome />}
                        >
                            {pendingCount > 0
                                ? t('playground.generateAnother', { defaultValue: 'Generate another · {{count}} running', count: pendingCount })
                                : referenceImages.length > 0
                                    ? t('playground.generateFromReferences', {
                                        defaultValue_one: 'Generate from {{count}} image',
                                        defaultValue_other: 'Generate from {{count}} images',
                                        count: referenceImages.length,
                                    })
                                    : t('playground.generate', { defaultValue: 'Generate' })}
                        </Button>
                        </Box>
                        </Tooltip>
                    </Stack>

                    {/* The results panel takes images too: dropping one here
                        says "I want to work on this", which is a different
                        intent from the reference row's "generate from this" —
                        so each lands where its outcome shows up. */}
                    <ImageGenResultsPanel
                        timeline={timeline}
                        visibleTimeline={visibleTimeline}
                        runsCount={runs.length}
                        importedCount={imported.length}
                        olderTimelineCount={olderTimelineCount}
                        desktopPanelHeight={desktopPanelHeight}
                        outputDir={outputDir}
                        historyTrackRef={historyTrackRef}
                        onDropFiles={handleDroppedFiles}
                        onImportFiles={(files) => { void handleImportImages(files); }}
                        onImportFromClipboard={() => { void handleImportFromClipboard(); }}
                        onOpenGallery={() => setGalleryOpen(true)}
                        onOpenImport={handleOpenImport}
                        onUseAsReference={(src) => { void handleUseAsReference(src); }}
                        onRemoveImport={handleRemoveImport}
                        onCancelRun={handleCancelRun}
                        onRetryRun={(run) => { void handleRetry(run); }}
                        onReuseRun={(run) => { void handleReuseRun(run); }}
                        onSaveRunAsProfile={profile && !reserved ? undefined : (run) => { void handleSaveRunAsProfile(run); }}
                        onOpenRunSource={handleOpenRunSource}
                        onOpenOutput={setSelectedImage}
                        onRemoveRun={handleRemoveRun}
                    />
                </Box>
            </UnifiedCard>
            <AssetPickerDialog
                open={libraryPickerOpen}
                remaining={MAX_EDIT_REFERENCE_IMAGES - referenceImages.length}
                onClose={() => setLibraryPickerOpen(false)}
                onPick={(assets) => { void handlePickFromLibrary(assets); }}
            />
            <Menu
                anchorEl={snippetAnchor}
                open={Boolean(snippetAnchor)}
                onClose={() => setSnippetAnchor(null)}
                slotProps={{ paper: { sx: { maxWidth: 360 } } }}
            >
                {snippets.map((snippet) => (
                    <MenuItem key={snippet.id} onClick={() => insertSnippet(snippet.text)}>
                        <ListItemText
                            primary={snippet.name}
                            secondary={snippet.text}
                            slotProps={{ secondary: { noWrap: true, sx: { fontSize: 12 } } }}
                        />
                    </MenuItem>
                ))}
                <MenuItem onClick={() => { setSnippetAnchor(null); navigate('/image/library?tab=snippets'); }} sx={{ fontSize: 13, color: 'primary.main', borderTop: snippets.length ? 1 : 0, borderColor: 'divider' }}>
                    {snippets.length
                        ? t('imageLibrary.manageSnippets', { defaultValue: 'Manage snippets…' })
                        : t('imageLibrary.noSnippets', { defaultValue: 'No snippets yet — add some in the library' })}
                </MenuItem>
            </Menu>
            {assistant && (
                <PromptAssistant
                    description={getPrompt()}
                    picture={assistant.picture}
                    close={() => setAssistant(null)}
                    replace={text => { setPrompt(text); setAssistant(null); }}
                    append={text => { tabActions.add(text); setAssistant(null); }}
                />
            )}
            {batch && (
                <BatchDialog groups={batch} count={count} onClose={() => setBatch(null)} onSubmit={groups => {
                    setBatch(null);
                    generate(groups);
                }} />
            )}
            <ImageGenLightbox
                onGetPrompt={(src, name) => { setSelectedImage(null); setAssistant({ picture: { src, name } }); }}
                selectedImage={selectedImage}
                onClose={() => setSelectedImage(null)}
                onKeyDown={handleLightboxKeyDown}
                lightboxRun={lightboxRun}
                lightboxFilm={lightboxFilm}
                onShowFrame={showLightboxFrame}
                promptCopied={promptCopied}
                onCopyPrompt={copyPrompt}
                reuseLabel={reuseLabel}
                onReuseRun={(run) => {
                    void handleReuseRun(run);
                    setSelectedImage(null);
                }}
                onSlice={(image) => setSliceTarget(image)}
                onDownload={(image) => { void handleDownload(image); }}
                referenceImages={referenceImages}
                onEditSketch={(index) => {
                    handleOpenSketch(index);
                    setSelectedImage(null);
                }}
                onUseAsReference={(src) => {
                    void handleUseAsReference(src);
                    setSelectedImage(null);
                }}
            />
            <ImageGenGalleryDialog
                open={galleryOpen}
                runs={runs}
                imported={imported}
                onClose={() => setGalleryOpen(false)}
                onOpenOutput={(run, imageIndex, src) => setSelectedImage(runImage(run, 'output', imageIndex, src))}
                onOpenSource={handleOpenRunSource}
                onOpenImport={handleOpenImport}
                onUseAsReference={(src) => { void handleUseAsReference(src); }}
                // Loading a request refills the panel behind the dialog, so the
                // dialog gets out of the way — otherwise the user is looking at
                // a grid while the thing they asked for happened elsewhere.
                onReuseRun={(run) => { setGalleryOpen(false); void handleReuseRun(run); }}
                onRetryRun={(run) => { void handleRetry(run); }}
                onCancelRun={handleCancelRun}
                onRemoveRun={handleRemoveRun}
                onRemoveImport={handleRemoveImport}
                onClearAll={reserved ? undefined : handleClearSession}
            />
            <ConfirmDialog
                open={pendingRemoval !== null}
                title={pendingRemoval?.kind === 'import'
                    ? t('playground.removeImportedTitle', {
                        defaultValue: 'Remove {{name}}?',
                        name: pendingImport?.name ?? '',
                    })
                    : t('playground.removeRunTitle', { defaultValue: 'Remove this generation?' })}
                description={pendingRemoval?.kind === 'import'
                    ? t('playground.removeImportedBody', { defaultValue: 'Removes it from the playground.' })
                    : t('playground.removeRunBody', {
                        defaultValue: 'Removes it from the playground. Images already written to the output folder stay on disk.',
                    })}
                confirmLabel={t('common.delete', { defaultValue: 'Delete' })}
                cancelLabel={t('common.cancel', { defaultValue: 'Cancel' })}
                confirmColor="error"
                onClose={() => setPendingRemoval(null)}
                onConfirm={handleConfirmRemoval}
            />
            {profile && !reserved && (
                <ConfirmDialog
                    open={confirmDeleteProfile}
                    title={t('imageProfile.deleteTitle', { defaultValue: 'Delete {{name}}?', name: profile.name })}
                    description={t('imageProfile.deleteBody', { defaultValue: 'Its references, prompts, settings and history are removed. Image files already generated stay in the output folder.' })}
                    confirmLabel={t('common.delete', { defaultValue: 'Delete' })}
                    cancelLabel={t('common.cancel', { defaultValue: 'Cancel' })}
                    confirmColor="error"
                    onClose={() => setConfirmDeleteProfile(false)}
                    onConfirm={() => {
                        setConfirmDeleteProfile(false);
                        removeImageProfile(profile.id);
                        dropProfileSession(profile.id);
                        navigate('/image/playground');
                    }}
                />
            )}
            <ImageSliceDialog
                open={sliceTarget !== null}
                src={sliceTarget?.src ?? null}
                prompt={sliceTarget?.prompt || sliceTarget?.label || ''}
                onClose={() => setSliceTarget(null)}
                showNotification={showNotification}
            />
            <Dialog open={customSizeOpen} onClose={() => setCustomSizeOpen(false)} maxWidth="xs" fullWidth>
                <Box component="form" noValidate onSubmit={(event) => {
                    event.preventDefault();
                    if (![customWidth, customHeight].every((part) => /^\d+$/.test(part) && Number.isSafeInteger(Number(part)) && Number(part) > 0)) {
                        setCustomSizeError(true);
                        return;
                    }
                    setSize(`${Number(customWidth)}x${Number(customHeight)}`);
                    setCustomSizeOpen(false);
                }}>
                    <DialogTitle>{t('playground.customSizeTitle', { defaultValue: 'Custom size' })}</DialogTitle>
                    <DialogContent>
                        <Stack direction="row" spacing={2} sx={{ pt: 1 }}>
                            <TextField
                                autoFocus
                                fullWidth
                                type="number"
                                label={t('playground.customWidth', { defaultValue: 'Width (px)' })}
                                value={customWidth}
                                onChange={(event) => { setCustomWidth(event.target.value); setCustomSizeError(false); }}
                                slotProps={{ htmlInput: { min: 1, step: 1, inputMode: 'numeric' } }}
                                error={customSizeError}
                            />
                            <TextField
                                fullWidth
                                type="number"
                                label={t('playground.customHeight', { defaultValue: 'Height (px)' })}
                                value={customHeight}
                                onChange={(event) => { setCustomHeight(event.target.value); setCustomSizeError(false); }}
                                slotProps={{ htmlInput: { min: 1, step: 1, inputMode: 'numeric' } }}
                                error={customSizeError}
                            />
                        </Stack>
                        {customSizeError && (
                            <Typography color="error" variant="caption" role="alert" sx={{ display: 'block', mt: 1 }}>
                                {t('playground.customSizeError', { defaultValue: 'Enter a positive whole number for width and height.' })}
                            </Typography>
                        )}
                    </DialogContent>
                    <DialogActions>
                        <Button onClick={() => setCustomSizeOpen(false)}>{t('common.cancel', { defaultValue: 'Cancel' })}</Button>
                        <Button type="submit" variant="contained">{t('common.confirm', { defaultValue: 'Confirm' })}</Button>
                    </DialogActions>
                </Box>
            </Dialog>
            <Dialog
                open={promptEditorOpen}
                onClose={() => setPromptEditorOpen(false)}
                maxWidth="md"
                fullWidth
            >
                <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1, pr: 1 }}>
                    <Typography variant="h6" component="span" sx={{ flex: 1, fontSize: fontSizes.title }}>
                        {t('playground.promptEditorTitle', { defaultValue: 'Prompt' })}
                    </Typography>
                    <PromptEditorCopyButton store={promptStore} label={copyPromptLabel} copiedLabel={promptCopiedLabel} />
                    <Tooltip title={t('playground.openPromptFile', { defaultValue: 'Open a text file as the prompt' })}>
                        <IconButton
                            onClick={() => promptFileInputRef.current?.click()}
                            aria-label={t('playground.openPromptFile', { defaultValue: 'Open a text file as the prompt' })}
                        >
                            <Description fontSize="small" />
                        </IconButton>
                    </Tooltip>
                    <IconButton
                        onClick={() => setPromptEditorOpen(false)}
                        aria-label={t('playground.promptEditorDone', { defaultValue: 'Done' })}
                    >
                        <Close />
                    </IconButton>
                </DialogTitle>
                <DialogContent dividers>
                    {/* Same state as the panel's field — this is a bigger window
                        onto the prompt, not a second prompt. */}
                    <PromptEditorField
                        store={promptStore}
                        onKeyDown={handlePromptKeyDown}
                        placeholder={t('playground.promptPlaceholder', { defaultValue: 'Describe the image you want to generate…' })}
                        helperText={t('playground.submitShortcut', { defaultValue: '⌘/Ctrl + Enter to generate' })}
                    />
                </DialogContent>
                <DialogActions sx={{ px: 3, py: 2 }}>
                    <Button variant="contained" onClick={() => setPromptEditorOpen(false)}>
                        {t('playground.promptEditorDone', { defaultValue: 'Done' })}
                    </Button>
                </DialogActions>
            </Dialog>
            <MaskEditorDialog
                open={maskTarget !== null}
                imageUrl={maskedReference?.previewUrl ?? null}
                imageName={maskedReference?.file.name}
                initial={maskInitial}
                onClose={() => setMaskTarget(null)}
                onSubmit={handleMaskSubmit}
                onRemove={maskedReference?.mask
                    ? () => { if (maskTarget !== null) handleRemoveMask(maskTarget); setMaskTarget(null); }
                    : undefined}
                showNotification={showNotification}
            />
            <SketchCanvasDialog
                open={sketchTarget !== null}
                size={size}
                initial={sketchInitial}
                onClose={() => setSketchTarget(null)}
                onSubmit={handleSketchSubmit}
                showNotification={showNotification}
            />
        </>
    );
};

export default ImageGenPlaygroundCard;

import { useCallback, useEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { extensionForMime, fetchBlob } from '@tingly/vision';
import { getOpenAIClient } from '@/services/modelApi';
import { loadPlaygroundSession, savePlaygroundSession } from '@/pages/image/utils/playgroundSession';
import { DEFAULT_DRAWING_ID } from '@/features/image/imageProfileTypes';
import { ensureDefaultDrawing, useImageProfilesReadFailed, useImageProfilesReady } from '@/features/image/imageProfileStore';
import { defaultDrawing, reviveSessionBlobs, toSessionImage } from './imageGenSession';
import { readImageSize } from './useImageGenRefs';
import type { ReferenceImage } from './ImageGenReferenceImages';
import type { Endpoint, GenerationRun, ImageReasoningEffort, ImportedImage, NativeImageOutput, Quality, ReferenceMask } from '../../../features/image/ImageGenPlayground.types';

const IMAGE_SCENARIO = 'imagegen';

// Keep playground output while navigating between pages in the current app session.
// This deliberately stays in memory: base64 images can quickly exceed sessionStorage quotas.
// A first submission switches routes immediately. Its controller, like the
// run, belongs to the session rather than to the panel that started it.
const inFlight = new Map<string, AbortController>();
let imageGenSessionRuns: GenerationRun[] = [];
let imageGenSessionImports: ImportedImage[] = [];
// Every mounted panel listens: a request outlives the page that sent it, so
// its result must reach whichever panel is mounted when it lands, not the
// instance that fired it (whose setState is gone with its page).
const sessionListeners = new Set<() => void>();
// False until the stored session is in (or memory already holds the newer
// one): saving before that would overwrite it with an empty list.
let sessionState: 'loading' | 'ready' | 'failed' = 'loading';
const subscribeSession = (listener: () => void) => {
    sessionListeners.add(listener);
    return () => { sessionListeners.delete(listener); };
};
// The durable copy is written here, not by a mounted panel, so a run that
// finishes while the person is on another page is kept too.
const commitSession = () => {
    sessionListeners.forEach((listener) => listener());
    if (sessionState === 'ready') void savePlaygroundSession({ runs: imageGenSessionRuns, imports: imageGenSessionImports });
};

export interface GenerationRequest {
    prompt: string;
    promptId?: string;
    promptName?: string;
    model: string;
    size: string;
    quality: Quality;
    reasoningEffort?: ImageReasoningEffort;
    count: number;
    output?: NativeImageOutput;
    sources: { file: File; previewUrl: string; mask?: ReferenceMask }[];
    // Set when re-running a failed run: its card flips back to pending
    // instead of a second card appearing.
    runId?: string;
}

type UseImageGenRunsNotification = (message: string, severity: 'success' | 'info' | 'warning' | 'error') => void;

const deletedProfiles = new Set<string>();

// Forgets one image profile's history — its runs and imports — when the
// profile itself is deleted, so nothing is left behind that no page shows.
export const dropProfileSession = (profileId: string) => {
    if (!profileId || profileId === DEFAULT_DRAWING_ID) return;
    deletedProfiles.add(profileId);
    for (const run of imageGenSessionRuns) {
        if (run.profileId === profileId) inFlight.get(run.id)?.abort();
    }
    imageGenSessionRuns = imageGenSessionRuns.filter((run) => run.profileId !== profileId);
    imageGenSessionImports = imageGenSessionImports.filter((item) => item.profileId !== profileId);
    commitSession();
};

// A direct Default URL needs history before the editor can mount. Share the
// read across Image routes, StrictMode remounts and navigations during load.
let loading: Promise<void> | undefined;
export const useDrawingHistory = () => {
    const { t } = useTranslation();
    const ready = useImageProfilesReady();
    const profilesFailed = useImageProfilesReadFailed();
    const state = useSyncExternalStore(subscribeSession, () => sessionState);
    useEffect(() => {
        if (!ready || loading) return;
        loading = loadPlaygroundSession<GenerationRun, ImportedImage>().then(({ runs: savedRuns, imports: savedImports, incomplete }) => {
            const runs = savedRuns.filter(run => !run.profileId || !deletedProfiles.has(run.profileId));
            const imports = savedImports.filter(item => !item.profileId || !deletedProfiles.has(item.profileId));
            reviveSessionBlobs(runs, imports);
            if (!profilesFailed && !incomplete) ensureDefaultDrawing(() => defaultDrawing(runs, imports));
            const changed = runs.length !== savedRuns.length || imports.length !== savedImports.length
                || imageGenSessionRuns.length > 0 || imageGenSessionImports.length > 0;
            imageGenSessionRuns = [...runs.map((run): GenerationRun => run.status === 'pending'
                ? { ...run, status: 'failed', error: t('playground.interruptedByReload', { defaultValue: 'Interrupted by a page reload' }) }
                : run), ...imageGenSessionRuns];
            imageGenSessionImports = [...imports, ...imageGenSessionImports];
            sessionState = incomplete ? 'failed' : 'ready';
            if (changed) commitSession();
            else sessionListeners.forEach(listener => listener());
        }).catch(() => {
            // Keep writes disabled after a failed read; retry on next mount.
            loading = undefined;
            sessionState = 'failed';
            sessionListeners.forEach(listener => listener());
        });
    }, [profilesFailed, ready, t]);
    return profilesFailed ? 'failed' : state;
};

const owner = (item: GenerationRun | ImportedImage) => item.profileId || DEFAULT_DRAWING_ID;

// The session half of the playground: the run/import history that survives
// page navigation (module-level copy) and page reloads (IndexedDB), plus the
// submission side of a run — firing the request, cancelling it, retrying a
// failed one.
//
// One session store holds every surface's history; `profileId` scopes what
// this panel sees and stamps what it adds (unset on disk = Default),
// so a profile's page shows that profile's work and nothing else.
export const useImageGenRuns = (showNotification: UseImageGenRunsNotification, profileId?: string) => {
    const { t } = useTranslation();
    const history = useDrawingHistory();
    const allRuns = useSyncExternalStore(subscribeSession, () => imageGenSessionRuns);
    const allImported = useSyncExternalStore(subscribeSession, () => imageGenSessionImports);
    const runs = useMemo(() => allRuns.filter((run) => owner(run) === profileId), [allRuns, profileId]);
    const imported = useMemo(() => allImported.filter((item) => owner(item) === profileId), [allImported, profileId]);
    const historyTrackRef = useRef<HTMLDivElement>(null);
    // The in-flight request behind each pending card, so its Cancel button
    // can abort the fetch instead of leaving the user to wait out the
    // gateway's timeout on a provider that has stopped answering.
    const pendingCount = runs.filter((run) => run.status === 'pending').length;

    // The session's two halves have one writer each: the module-level copy (what
    // survives navigation between pages) and the React state must move together,
    // and a caller that has to remember both in the right order eventually won't.
    const updateRuns = useCallback((updater: (currentRuns: GenerationRun[]) => GenerationRun[]) => {
        imageGenSessionRuns = updater(imageGenSessionRuns);
        commitSession();
    }, []);

    const updateImports = useCallback((updater: (currentImports: ImportedImage[]) => ImportedImage[]) => {
        imageGenSessionImports = updater(imageGenSessionImports);
        commitSession();
    }, []);

    useEffect(() => {
        const frame = requestAnimationFrame(() => {
            const track = historyTrackRef.current;
            // Sideways on the stacked strip, down on the wrapping workbench.
            if (track) track.scrollTo({ left: track.scrollWidth, top: track.scrollHeight, behavior: 'smooth' });
        });
        return () => cancelAnimationFrame(frame);
    }, [imported.length, pendingCount, runs.length]);

    // One path for a fresh request and a retry, so a retry is the same call
    // the original was and not a re-implementation that drifts.
    const runGeneration = useCallback(async (request: GenerationRequest, drawingId = profileId) => {
        const runId = request.runId ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`;
        // The endpoint is a consequence of the inputs, not a mode the user
        // picks: references present → edits, none → generations. Which
        // providers can serve either is the gateway's concern, not this
        // panel's (see .design/image-edit.md).
        const endpoint: Endpoint = request.sources.length > 0 ? 'edits' : 'generations';
        const { output, count } = request;
        const pendingRun: GenerationRun = {
            id: runId,
            profileId: drawingId,
            promptId: request.promptId,
            promptName: request.promptName,
            createdAt: Date.now(),
            endpoint,
            prompt: request.prompt,
            model: request.model,
            size: request.size,
            quality: request.quality,
            reasoningEffort: output ? undefined : request.reasoningEffort ?? 'auto',
            count,
            output,
            images: [],
            sourceImages: endpoint === 'edits' ? request.sources.map((ref) => ref.previewUrl) : undefined,
            sourceBlobs: endpoint === 'edits' ? request.sources.map((ref) => ref.file) : undefined,
            mask: request.sources[0]?.mask,
            status: 'pending',
        };
        updateRuns((currentRuns) => (currentRuns.some((run) => run.id === runId)
            ? currentRuns.map((run) => (run.id === runId ? { ...pendingRun, createdAt: run.createdAt } : run))
            : [...currentRuns, pendingRun]));
        const controller = new AbortController();
        inFlight.set(runId, controller);
        try {
            const client = await getOpenAIClient(IMAGE_SCENARIO);
            const editFiles = request.sources.map((ref) => ref.file);
            // The mask belongs to the first reference because that is the one
            // the API applies it to; nothing here chooses which image it is.
            const mask = request.sources[0]?.mask?.file;
            // The pinned JS SDK predates GIF/SVG. Both JSON and multipart pass
            // these options through; omit them entirely for other providers.
            const options: Record<string, unknown> = output
                ? { output_format: output.format }
                : { reasoning_effort: request.reasoningEffort ?? 'auto' };
            if (output?.format === 'gif') {
                options.frame_count = output.frames;
                options.frame_duration_ms = output.durationMs;
            } else if (output?.format === 'svg' && (output.author || output.effort)) {
                // Omit the entire override for projects using the default author.
                // The SDK flattens nested options into svg[model] etc. for edits.
                options.svg = {
                    ...(output.author ? { model: output.author } : {}),
                    ...(output.effort ? { reasoning: { effort: output.effort } } : {}),
                };
            }
            const response = endpoint === 'edits'
                ? await client.images.edit({
                    ...options,
                    image: editFiles.length === 1 ? editFiles[0] : editFiles,
                    ...(mask ? { mask } : {}),
                    model: request.model,
                    prompt: request.prompt,
                    n: count,
                    size: request.size as any,
                    quality: request.quality as any,
                }, { signal: controller.signal })
                : await client.images.generate({
                    ...options,
                    model: request.model,
                    prompt: request.prompt,
                    n: count,
                    size: request.size as any,
                    quality: request.quality,
                }, { signal: controller.signal });
            const images = (response.data ?? []).map(toSessionImage);
            if (output) {
                const mime = output.format === 'gif' ? 'image/gif' : 'image/svg+xml';
                if (!images.length || images.some(image => image.blob?.type !== mime)) {
                    for (const image of images) {
                        if (image.blob && image.url) URL.revokeObjectURL(image.url);
                    }
                    throw new Error(t('playground.outputMismatch', {
                        defaultValue: 'No valid {{format}} returned. Check model support and account access.',
                        format: output.format.toUpperCase(),
                    }));
                }
            }
            updateRuns((currentRuns) => currentRuns.map((run) => (
                run.id === runId ? { ...run, images, status: 'completed', error: undefined } : run
            )));
        } catch (error: any) {
            if (controller.signal.aborted) {
                // The user asked for this; the card records it so the request
                // is still there to retry, and no toast second-guesses them.
                updateRuns((currentRuns) => currentRuns.map((run) => (
                    run.id === runId
                        ? { ...run, status: 'failed', error: t('playground.cancelled', { defaultValue: 'Cancelled' }) }
                        : run
                )));
                return;
            }
            const status = error?.status ? `${error.status}: ` : '';
            const message = error?.error?.message || error?.message || t('playground.requestFailed', { defaultValue: 'Request failed' });
            updateRuns((currentRuns) => currentRuns.map((run) => (
                run.id === runId ? { ...run, status: 'failed', error: `${status}${message}` } : run
            )));
            showNotification(`${status}${message}`, 'error');
        } finally {
            inFlight.delete(runId);
        }
    }, [profileId, showNotification, t, updateRuns]);

    const handleCancelRun = useCallback((id: string) => {
        inFlight.get(id)?.abort();
    }, []);

    // A run's references survive as blob URLs (or, in old sessions, data URLs), so
    // they are read back into files here — the shape both retry (same request again) and re-entry (same
    // request, editable) need. The bytes and the pixel size come from two
    // independent decodes of the same image, so they are awaited together
    // rather than one after the other.
    const runSourcesToReferences = useCallback((run: GenerationRun): Promise<ReferenceImage[]> => Promise.all(
        (run.sourceImages ?? []).map(async (src, index): Promise<ReferenceImage> => {
            const [blob, size] = await Promise.all([fetchBlob(src), readImageSize(src)]);
            const file = new File([blob], `reference-${index + 1}.${extensionForMime(blob.type)}`, { type: blob.type || 'image/png' });
            return {
                file,
                previewUrl: URL.createObjectURL(file),
                source: 'upload',
                ...(size ?? {}),
                // The mask comes back with the image it was painted on, so a
                // retry is the request that failed rather than a repaint of
                // the whole image, and re-entry hands back a mask that can
                // still be edited.
                ...(index === 0 && run.mask ? { mask: run.mask } : {}),
            };
        }),
    ), []);

    const handleRetry = useCallback(async (run: GenerationRun) => {
        try {
            const sources = await runSourcesToReferences(run);
            await runGeneration({
                prompt: run.prompt,
                promptId: run.promptId,
                promptName: run.promptName,
                model: run.model,
                size: run.size,
                quality: run.quality,
                reasoningEffort: run.reasoningEffort ?? 'auto',
                count: run.count ?? 1,
                output: run.output,
                sources,
                runId: run.id,
            });
        } catch {
            showNotification(t('playground.requestFailed', { defaultValue: 'Request failed' }), 'error');
        }
    }, [runGeneration, runSourcesToReferences, showNotification, t]);

    // Brings images into the results panel. Same decoding as a reference (data
    // URL up front, so one representation renders everywhere), different
    // destination: nothing here is sent to a model.
    const handleImportImages = useCallback(async (files: FileList | File[], drawingId = profileId) => {
        const incoming = Array.from(files).filter((file) => file.type.startsWith('image/'));
        if (incoming.length === 0) return;
        const items = await Promise.all(incoming.map(async (file): Promise<ImportedImage> => {
            const src = URL.createObjectURL(file);
            return {
                id: `${Date.now()}-${Math.random().toString(36).slice(2)}`,
                src,
                blob: file,
                name: file.name,
                bytes: file.size,
                createdAt: Date.now(),
                profileId: drawingId,
                ...(await readImageSize(src) ?? {}),
            };
        }));
        if (drawingId && deletedProfiles.has(drawingId)) {
            items.forEach(item => URL.revokeObjectURL(item.src));
            return;
        }
        updateImports((current) => [...current, ...items]);
    }, [profileId, updateImports]);

    const removeRun = useCallback((id: string) => {
        updateRuns((currentRuns) => currentRuns.filter((run) => run.id !== id));
    }, [updateRuns]);

    const removeImport = useCallback((id: string) => {
        updateImports((current) => current.filter((item) => item.id !== id));
    }, [updateImports]);

    // Puts a copy of a run into another surface's history — the run a profile
    // was saved from, so the profile's page opens on the result that made it
    // worth keeping. The images are shared, not duplicated in memory.
    const copyRunToProfile = useCallback((run: GenerationRun, targetProfileId: string) => {
        const copy: GenerationRun = { ...run, id: `${Date.now()}-${Math.random().toString(36).slice(2)}`, profileId: targetProfileId };
        updateRuns((current) => [...current, copy]);
    }, [updateRuns]);

    // Empties this surface's history only — clearing a profile's page must
    // not take the default Playground's (or another profile's) work with it.
    const clearSession = useCallback(() => {
        if (!profileId || profileId === DEFAULT_DRAWING_ID) return;
        runs.forEach((run) => inFlight.get(run.id)?.abort());
        updateRuns((current) => current.filter((run) => run.profileId !== profileId));
        updateImports((current) => current.filter((item) => item.profileId !== profileId));
    }, [profileId, runs, updateImports, updateRuns]);

    return {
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
        handleImportImages,
        removeRun,
        removeImport,
    };
};

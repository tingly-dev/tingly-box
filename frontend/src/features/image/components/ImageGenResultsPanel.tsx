import { Box, Button, ButtonBase, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useCallback, useMemo, useRef, useState } from 'react';
import { ContentPaste, FileUpload, Photo, ViewGallery } from '@/components/icons';
import { CopyIconButton } from '@tingly/ui/components/CopyIconButton';
import { fontMono } from '@tingly/ui/theme/fonts';
import GenerationRunCard from './GenerationRunCard';
import ImportedImageCard from './ImportedImageCard';
import { BatchPreview } from './BatchPreview';
import { ResultStage } from './ResultStage';
import PanelAction from './PanelAction';
import { buildGalleryTiles } from './imageGenSession';
import type { GenerationRun, ImportedImage, SelectedImage } from '../ImageGenPlayground.types';
import { radius } from '@tingly/ui/theme/radius';

// One timeline for the results panel: images brought in to work on and
// images the model produced, in the order they arrived. Two lists would
// make "where did my image go" a question the user has to ask.
export type ImageGenTimelineEntry =
    | { kind: 'import'; at: number; item: ImportedImage }
    | { kind: 'run'; at: number; run: GenerationRun };

interface ImageGenResultsPanelProps {
    timeline: ImageGenTimelineEntry[];
    visibleTimeline: ImageGenTimelineEntry[];
    runsCount: number;
    importedCount: number;
    olderTimelineCount: number;
    desktopPanelHeight: string | number;
    // Where generated images are written on disk; shown under the results,
    // next to the images it is about.
    outputDir?: string;
    // Return to the newest entry when a request arrives.
    historyTrackRef: React.RefObject<HTMLDivElement | null>;
    onDropFiles: (files: FileList | File[], onImages: (images: File[]) => void) => void;
    onImportFiles: (files: FileList | File[]) => void;
    onImportFromClipboard: () => void;
    onOpenGallery: () => void;
    onOpenImport: (item: ImportedImage) => void;
    onUseAsReference: (src: string) => void;
    onRemoveImport: (id: string) => void;
    onCancelRun: (id: string) => void;
    onRetryRun: (run: GenerationRun) => void;
    onReuseRun: (run: GenerationRun) => void;
    onSaveRunAsProfile?: (run: GenerationRun) => void;
    onOpenRunSource: (run: GenerationRun, index: number) => void;
    onDownload: (image: SelectedImage) => void;
    onOpenOutput: (image: SelectedImage) => void;
    onRemoveRun: (id: string) => void;
}

// A single result opens at full size, a batch opens side by side, and
// unfinished requests keep their cancel and retry controls in view.
const ImageGenResultsPanel: React.FC<ImageGenResultsPanelProps> = ({
    timeline,
    visibleTimeline,
    runsCount,
    importedCount,
    olderTimelineCount,
    desktopPanelHeight,
    outputDir,
    historyTrackRef,
    onDropFiles,
    onImportFiles,
    onImportFromClipboard,
    onOpenGallery,
    onOpenImport,
    onUseAsReference,
    onRemoveImport,
    onCancelRun,
    onRetryRun,
    onReuseRun,
    onSaveRunAsProfile,
    onOpenRunSource,
    onDownload,
    onOpenOutput,
    onRemoveRun,
}) => {
    const { t, i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    // Keep the preview bounded to recent requests. The overview still searches all images.
    const outputs = useMemo(() => buildGalleryTiles(
        visibleTimeline.flatMap(entry => entry.kind === 'run' ? [entry.run] : []), [],
    ).filter(tile => tile.kind === 'output'), [visibleTimeline]);
    const newest = timeline.at(-1);
    type View = 'preview' | 'batch' | 'history';
    const [view, setView] = useState<{ id?: string; mode: View; batchId?: string }>();
    const latestId = newest?.kind === 'run' ? newest.run.id : newest?.item.id;
    const latestRun = outputs[0]?.run;
    const selectedBatch = view?.id === latestId && view?.batchId
        ? outputs.find(tile => tile.run.id === view.batchId)?.run : undefined;
    const activeRun = selectedBatch ?? latestRun;
    const batch = activeRun && Math.max(activeRun.images.length, activeRun.count ?? 1) > 1 ? activeRun : undefined;
    const compare = useCallback((batchId: string) => setView({ id: latestId, mode: 'batch', batchId }), [latestId]);
    const pending = visibleTimeline.some(entry => entry.kind === 'run' && entry.run.status === 'pending');
    const defaultMode = pending || newest?.kind !== 'run' || latestRun?.id !== latestId ? 'history' : batch ? 'batch' : 'preview';
    const mode = view && view.id === latestId && (view.mode !== 'batch' || batch) ? view.mode : defaultMode;
    const preview = outputs.length > 0 && mode !== 'history';
    const tab = (value: View, label: string) => (
        <Button size="small" variant={mode === value ? 'contained' : 'text'} aria-pressed={mode === value}
            onClick={() => setView({ id: latestId, mode: value, batchId: value === 'history' ? undefined : selectedBatch?.id })}>
            {label}
        </Button>
    );

    // The run cards are memoised, so what they are handed must not change
    // identity when the panel re-renders; these forward to the newest props.
    const runHandlers = { onCancelRun, onRetryRun, onReuseRun, onSaveRunAsProfile, onOpenRunSource, onUseAsReference, onOpenOutput, onRemoveRun };
    const latest = useRef(runHandlers);
    latest.current = runHandlers;
    const cardHandlers = useMemo(() => ({
        onCancel: (id: string) => latest.current.onCancelRun(id),
        onRetry: (run: GenerationRun) => latest.current.onRetryRun(run),
        onReuse: (run: GenerationRun) => latest.current.onReuseRun(run),
        onOpenSource: (run: GenerationRun, index: number) => latest.current.onOpenRunSource(run, index),
        onUseAsReference: (src: string) => latest.current.onUseAsReference(src),
        onOpenOutput: (image: SelectedImage) => latest.current.onOpenOutput(image),
        onRemove: (id: string) => latest.current.onRemoveRun(id),
        onSaveAsProfile: (run: GenerationRun) => latest.current.onSaveRunAsProfile?.(run),
    }), []);
    const importFileInputRef = useRef<HTMLInputElement>(null);
    // Its own words, not the reference row's "Browse" / "Paste": what lands
    // here is worked on as it is (crop, slice, mask), not generated from.
    const importLabel = t('playground.importFile', { defaultValue: 'Import' });
    const importClipboardLabel = t('playground.importClipboard', { defaultValue: 'From clipboard' });
    const outputDirLine = outputDir ? (
        <Stack
            direction="row"
            spacing={0.5}
            data-testid="imagegen-output-dir"
            sx={{ alignItems: 'center', minWidth: 0, color: 'text.secondary' }}
        >
            <Typography variant="caption" sx={{ flexShrink: 0 }}>
                {t('playground.outputDirLabel', { defaultValue: 'Generated images are saved to' })}:
            </Typography>
            <Typography
                variant="caption"
                sx={{ fontFamily: fontMono, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                title={outputDir}
            >
                {outputDir}
            </Typography>
            <CopyIconButton
                value={outputDir}
                label={t('common.copy', { defaultValue: 'Copy' })}
                copiedLabel={t('common.copied', { defaultValue: 'Copied!' })}
                iconSize={14}
                sx={{ p: 0.25 }}
            />
        </Stack>
    ) : null;
    return (
        <Box
            data-testid="imagegen-preview-panel"
            onDragOver={(event) => event.preventDefault()}
            onDrop={(event) => {
                event.preventDefault();
                if (event.dataTransfer.files?.length) {
                    onDropFiles(event.dataTransfer.files, onImportFiles);
                }
            }}
            sx={{
                minWidth: 0,
                minHeight: 0,
                height: { xs: 'clamp(510px, 70svh, 740px)', lg: desktopPanelHeight },
                border: '1px solid',
                borderColor: 'divider',
                borderRadius: radius.card,
                bgcolor: preview ? 'background.paper' : 'action.hover',
                p: { xs: 1.25, sm: 2 },
                display: 'flex',
                alignItems: timeline.length === 0 ? 'center' : 'stretch',
                justifyContent: timeline.length === 0 ? 'center' : 'flex-start',
                overflow: 'hidden',
            }}
        >
            <input
                ref={importFileInputRef}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                multiple
                hidden
                onChange={(event) => {
                    if (event.target.files?.length) onImportFiles(event.target.files);
                    event.target.value = '';
                }}
            />
            {timeline.length === 0 ? (
                <Stack
                    spacing={1}
                    sx={{
                        alignItems: "center",
                        color: 'text.secondary',
                        textAlign: 'center'
                    }}>
                    <Photo sx={{ fontSize: 44, opacity: 0.45 }} />
                    <Typography variant="subtitle2" sx={{
                        color: "text.secondary"
                    }}>
                        {t('playground.previewEmpty', { defaultValue: 'Generated images appear here' })}
                    </Typography>
                    <Typography variant="caption" sx={{
                        color: "text.disabled"
                    }}>
                        {t('playground.previewHint', { defaultValue: 'To crop, slice or mask an image without generating, import it here.' })}
                    </Typography>
                    <Stack direction="row" spacing={0.5} sx={{ pt: 0.5 }}>
                        <Button
                            size="small"
                            color="inherit"
                            startIcon={<FileUpload fontSize="small" />}
                            onClick={() => importFileInputRef.current?.click()}
                            sx={{ color: 'text.secondary', '&:hover': { color: 'primary.main' } }}
                        >
                            {importLabel}
                        </Button>
                        <Button
                            size="small"
                            color="inherit"
                            startIcon={<ContentPaste fontSize="small" />}
                            onClick={onImportFromClipboard}
                            sx={{ color: 'text.secondary', '&:hover': { color: 'primary.main' } }}
                        >
                            {importClipboardLabel}
                        </Button>
                    </Stack>
                    {outputDirLine && <Box sx={{ pt: 2, maxWidth: '100%' }}>{outputDirLine}</Box>}
                </Stack>
            ) : (
                <Stack spacing={1.5} sx={{ width: '100%', minWidth: 0, height: '100%' }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                        {outputs.length ? (
                            <Stack direction="row" sx={{ gap: 0.5 }}>
                                {batch && tab('batch', zh ? '同批对比' : 'Compare')}
                                {tab('preview', zh ? '大图' : 'Preview')}
                                {tab('history', t('playground.sessionOutputs', { defaultValue: 'History' }))}
                            </Stack>
                        ) : (
                            <Typography variant="subtitle2">{t('playground.sessionOutputs')}</Typography>
                        )}
                        <Typography
                            variant="caption"
                            sx={{
                                color: "text.secondary",
                                flexShrink: 0,
                                whiteSpace: 'nowrap',
                            }}
                        >
                            {[
                                runsCount > 0 && (runsCount === 1
                                    ? t('playground.runCountOne', { defaultValue: '1 generation' })
                                    : t('playground.runCount', {
                                        defaultValue: '{{count}} generations',
                                        count: runsCount,
                                    })),
                                importedCount > 0 && t('playground.importCount', {
                                    defaultValue: '{{count}} imported',
                                    count: importedCount,
                                }),
                            ].filter(Boolean).join(' · ')}
                        </Typography>
                        {/* The same two ways in as the empty state offers: the
                            strip filling up must not take them away. Plus the way
                            out of the strip itself, which is what a session with
                            thirty images actually needs. */}
                        <Stack direction="row" spacing={0.5} sx={{ flexShrink: 0, ml: 'auto' }}>
                            <PanelAction
                                label={t('playground.gallery.action', { defaultValue: 'Overview' })}
                                icon={<ViewGallery fontSize="small" />}
                                onClick={onOpenGallery}
                                testId="imagegen-open-gallery"
                            />
                            <PanelAction
                                label={importLabel}
                                icon={<FileUpload fontSize="small" />}
                                onClick={() => importFileInputRef.current?.click()}
                            />
                            <PanelAction
                                label={importClipboardLabel}
                                icon={<ContentPaste fontSize="small" />}
                                onClick={onImportFromClipboard}
                            />
                        </Stack>
                    </Box>

                    {batch && mode === 'batch' ? (
                        <BatchPreview run={batch} onOpen={onOpenOutput} />
                    ) : preview ? (
                        <ResultStage
                            key={batch?.id ?? latestId}
                            outputs={batch ? outputs.filter(tile => tile.run.id === batch.id) : outputs}
                            onOpen={onOpenOutput}
                            onDownload={onDownload}
                            onUseAsReference={onUseAsReference}
                            onReuse={onReuseRun}
                        />
                    ) : (
                        <Box
                            ref={historyTrackRef}
                            data-testid="imagegen-history-track"
                            sx={{
                                display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gridAutoRows: 'max-content',
                                flex: 1, minHeight: 0, overflowY: 'auto', overflowAnchor: 'none',
                                gap: 1.5, scrollbarWidth: 'thin', pb: 0.5,
                            }}
                        >
                            {[...visibleTimeline].reverse().map((entry) => (entry.kind === 'import' ? (
                                <ImportedImageCard
                                    key={entry.item.id}
                                    item={entry.item}
                                    onOpen={() => onOpenImport(entry.item)}
                                    onUseAsReference={() => onUseAsReference(entry.item.src)}
                                    onRemove={() => onRemoveImport(entry.item.id)}
                                />
                            ) : (
                                <GenerationRunCard
                                    key={entry.run.id}
                                    run={entry.run}
                                    {...cardHandlers}
                                    onCompare={compare}
                                    onSaveAsProfile={onSaveRunAsProfile ? cardHandlers.onSaveAsProfile : undefined}
                                />
                            )))}
                            {olderTimelineCount > 0 && (
                                <ButtonBase onClick={onOpenGallery} data-testid="imagegen-history-view-all"
                                    sx={{ p: 1.5, gap: 1, color: 'primary.main', border: '1px dashed', borderColor: 'divider', borderRadius: radius.row }}>
                                    <ViewGallery fontSize="small" />
                                    {zh ? `总览 · 查看更早的 ${olderTimelineCount} 条记录` : `Overview · ${olderTimelineCount} older entries`}
                                </ButtonBase>
                            )}
                        </Box>
                    )}
                    {outputDirLine}
                </Stack>
            )}
        </Box>
    );
};

export default ImageGenResultsPanel;

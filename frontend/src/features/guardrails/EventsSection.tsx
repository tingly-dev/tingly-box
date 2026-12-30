import TimeRangeControl from '@tingly/ui/components/TimeRangeControl';
import StatusDot from '@tingly/ui/components/StatusDot';
import { Fragment, useCallback, useEffect, useMemo, useState } from 'react';
import {
    Box,
    Button,
    Collapse,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    IconButton,
    Paper,
    Stack,
    Table,
    TableBody,
    TableCell,
    TableContainer,
    TableHead,
    TablePagination,
    TableRow,
    Typography,
} from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import type { ChipTone } from '@tingly/ui/theme/chip';
import {
    DeleteOutline,
    History as HistoryIcon,
    KeyboardArrowDown,
    KeyboardArrowUp,
    Refresh as RefreshIcon,
} from '@/components/icons';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { formatTimestamp } from '@/utils/datetime';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { tableCardSx, tableEmptySx, tableHeaderBarSx, tableTitleSx, tableToolbarSx } from '@tingly/ui/theme/table';
import { fontWeights, textRole } from '@tingly/ui/theme/text';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { radius } from '@tingly/ui/theme/radius';

type GuardrailsHistoryEntry = {
    time: string;
    scenario: string;
    model: string;
    provider: string;
    direction: string;
    phase: string;
    verdict: string;
    block_message?: string;
    preview?: string;
    command_name?: string;
    alias_hits?: string[];
    reasons?: Array<{ policy_id?: string; policy_name?: string; reason?: string }>;
};

const VERDICT_OPTIONS = [
    { value: 'all', label: 'All' },
    { value: 'allow', label: 'allow' },
    { value: 'review', label: 'review' },
    { value: 'block', label: 'block' },
    { value: 'mask', label: 'mask' },
] as const;
const TIME_OPTIONS = [
    { value: 'all', label: 'All Time' },
    { value: '1h', label: '1 Hour' },
    { value: '24h', label: '24 Hours' },
    { value: '7d', label: '7 Days' },
] as const;

type TimeFilter = (typeof TIME_OPTIONS)[number]['value'];

// The history endpoint returns at most 200 entries (the store caps there) and
// takes no limit/offset parameters, so the list is paged client-side over the
// fetched, filtered set: 100 rows per page.
const PAGE_SIZE = 100;

const verdictColor = (verdict: string): ChipTone => {
    switch (verdict) {
        case 'block':
            return 'error';
        case 'review':
            return 'warning';
        case 'mask':
            return 'info';
        case 'allow':
            return 'success';
        default:
            return 'neutral';
    }
};

const compactList = (values?: string[]) => {
    if (!values || values.length === 0) return '-';
    if (values.length === 1) return values[0];
    return `${values[0]} +${values.length - 1}`;
};

const toggleVerdict = (values: string[], target: string) => {
    if (target === 'all') return [];
    return values.includes(target) ? values.filter((value) => value !== target) : [...values, target];
};

const withinTimeWindow = (timestamp: string, timeFilter: TimeFilter) => {
    if (timeFilter === 'all') return true;
    const entryTime = new Date(timestamp).getTime();
    if (Number.isNaN(entryTime)) return true;

    const diff = Date.now() - entryTime;
    if (timeFilter === '1h') return diff <= 60 * 60 * 1000;
    if (timeFilter === '24h') return diff <= 24 * 60 * 60 * 1000;
    if (timeFilter === '7d') return diff <= 7 * 24 * 60 * 60 * 1000;
    return true;
};

// The lower zone of Security Guardrail: the event summary and the same history
// table the standalone History page had, with its verdict/time filters.
const EventsSection = () => {
    const notify = useNotify();
    const [loading, setLoading] = useState(true);
    const [entries, setEntries] = useState<GuardrailsHistoryEntry[]>([]);
    const [expandedRows, setExpandedRows] = useState<Set<number>>(new Set());
    const [selectedVerdicts, setSelectedVerdicts] = useState<string[]>([]);
    const [timeFilter, setTimeFilter] = useState<TimeFilter>('all');
    const [page, setPage] = useState(0);
    const [clearConfirmOpen, setClearConfirmOpen] = useState(false);

    const loadHistory = useCallback(async () => {
        try {
            setLoading(true);
            const result = await api.getGuardrailsHistory();
            setEntries(Array.isArray(result?.data) ? result.data : []);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to load guardrails history.');
            setEntries([]);
        } finally {
            setLoading(false);
        }
    }, [notify]);

    useEffect(() => {
        void loadHistory();
    }, [loadHistory]);

    const handleClear = async () => {
        try {
            const result = await api.clearGuardrailsHistory();
            if (!result?.success) {
                notify.error(result?.error || 'Failed to clear history.');
                return;
            }
            setEntries([]);
            setExpandedRows(new Set());
            setPage(0);
            setClearConfirmOpen(false);
            notify.success('Guardrails history cleared.');
        } catch (error: any) {
            notify.error(error?.message || 'Failed to clear history.');
        }
    };

    const toggleRow = (index: number) => {
        const next = new Set(expandedRows);
        if (next.has(index)) {
            next.delete(index);
        } else {
            next.add(index);
        }
        setExpandedRows(next);
    };

    const filteredEntries = useMemo(
        () =>
            entries.filter((entry) => {
                if (selectedVerdicts.length > 0 && !selectedVerdicts.includes(entry.verdict)) {
                    return false;
                }
                return withinTimeWindow(entry.time, timeFilter);
            }),
        [entries, selectedVerdicts, timeFilter]
    );

    // A new filter or a refreshed list starts at page 1; shrinking the list
    // clamps the current page so it can never point past the end.
    useEffect(() => {
        setPage(0);
    }, [selectedVerdicts, timeFilter]);

    const pageCount = Math.max(1, Math.ceil(filteredEntries.length / PAGE_SIZE));
    const currentPage = Math.min(page, pageCount - 1);
    const pageStart = currentPage * PAGE_SIZE;
    const pagedEntries = filteredEntries.slice(pageStart, pageStart + PAGE_SIZE);

    const summary = useMemo(() => {
        const count = (verdict: string) => entries.filter((entry) => entry.verdict === verdict).length;
        return {
            total: entries.length,
            allow: count('allow'),
            review: count('review'),
            block: count('block'),
            mask: count('mask'),
        };
    }, [entries]);

    const rowCountLabel = `Events (${filteredEntries.length})`;
    const filtersActive = selectedVerdicts.length > 0 || timeFilter !== 'all';

    return (
        <>
            <Paper elevation={0} sx={tableCardSx}>
                <Box sx={tableHeaderBarSx}>
                    <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', justifyContent: 'space-between', width: '100%' }}>
                        <Typography variant="h6" sx={tableTitleSx}>{rowCountLabel}</Typography>
                        <Stack direction="row" spacing={1}>
                            <Button
                                variant="outlined"
                                size="small"
                                startIcon={<RefreshIcon />}
                                onClick={loadHistory}
                                disabled={loading}
                            >
                                Refresh
                            </Button>
                            <Button
                                variant="outlined"
                                size="small"
                                color="error"
                                startIcon={<DeleteOutline />}
                                onClick={() => setClearConfirmOpen(true)}
                            >
                                Clear
                            </Button>
                        </Stack>
                    </Stack>
                </Box>

                {/* Event summary by final verdict. Counts are plain numbers; the
                    verdict's colour sits on its dot. */}
                <Box sx={{ px: { xs: 2, sm: 3 }, pt: 2 }}>
                    <Stack
                        direction="row"
                        useFlexGap
                        spacing={{ xs: 1.5, md: 4 }}
                        sx={{ flexWrap: 'wrap' }}
                    >
                        {([
                            { label: 'Total Events', value: summary.total },
                            { label: 'Allow', value: summary.allow, tone: 'success' },
                            { label: 'Review', value: summary.review, tone: 'warning' },
                            { label: 'Blocked', value: summary.block, tone: 'error' },
                            { label: 'Masked', value: summary.mask, tone: 'warning' },
                        ] as const).map((row) => (
                            <Stack key={row.label} direction="row" spacing={1} sx={{ alignItems: 'center', minWidth: 96 }}>
                                {'tone' in row && <StatusDot tone={row.tone} />}
                                <Typography variant="body2" sx={{ color: 'text.secondary' }}>{row.label}</Typography>
                                <Typography variant="body2" sx={{ color: 'text.primary', fontWeight: fontWeights.semibold, ...textRole.numeric }}>
                                    {row.value}
                                </Typography>
                            </Stack>
                        ))}
                    </Stack>
                </Box>

                <Box sx={tableToolbarSx}>
                    <Stack
                        direction={{ xs: 'column', lg: 'row' }}
                        spacing={2}
                        sx={{ alignItems: { xs: 'flex-start', lg: 'center' }, justifyContent: 'space-between' }}
                    >
                        <Stack spacing={1.25}>
                            <Stack direction={{ xs: 'column', md: 'row' }} spacing={1} sx={{ alignItems: { xs: 'flex-start', md: 'center' } }}>
                                <Typography variant="caption" sx={{ color: 'text.secondary', minWidth: 44 }}>
                                    Verdict
                                </Typography>
                                <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: 'wrap' }}>
                                    {VERDICT_OPTIONS.map((option) => {
                                        const selected = option.value === 'all' ? selectedVerdicts.length === 0 : selectedVerdicts.includes(option.value);
                                        return (
                                            <Tag
                                                key={option.value}
                                                label={option.label}
                                                tone={option.value === 'all' ? (selected ? 'primary' : 'neutral') : (selected ? verdictColor(option.value) : 'neutral')}
                                                look={selected ? 'soft' : 'outline'}
                                                onClick={() => setSelectedVerdicts((current) => toggleVerdict(current, option.value))}
                                                size="lg"
                                                sx={{ textTransform: option.value === 'all' ? 'none' : 'capitalize' }}
                                            />
                                        );
                                    })}
                                </Stack>
                            </Stack>
                            <Stack direction={{ xs: 'column', md: 'row' }} spacing={1} sx={{ alignItems: { xs: 'flex-start', md: 'center' } }}>
                                <Typography variant="caption" sx={{ color: 'text.secondary', minWidth: 44 }}>
                                    Time
                                </Typography>
                                {/* The same segmented range control as the usage pages. */}
                                <TimeRangeControl
                                    value={timeFilter}
                                    onChange={setTimeFilter}
                                    ariaLabel="Time"
                                    presets={[...TIME_OPTIONS]}
                                />
                            </Stack>
                        </Stack>
                        {filtersActive && (
                            <Button
                                size="small"
                                variant="text"
                                onClick={() => {
                                    setSelectedVerdicts([]);
                                    setTimeFilter('all');
                                }}
                            >
                                Reset
                            </Button>
                        )}
                    </Stack>
                </Box>

                {filteredEntries.length > 0 && (
                    <TablePagination
                        component="div"
                        count={filteredEntries.length}
                        rowsPerPage={PAGE_SIZE}
                        rowsPerPageOptions={[]}
                        page={currentPage}
                        onPageChange={(_, nextPage) => setPage(nextPage)}
                        sx={{
                            borderTop: '1px solid',
                            borderColor: 'divider',
                            '& .MuiTablePagination-toolbar': { minHeight: 44 },
                            '& .MuiTablePagination-displayedRows': { fontSize: fontSizes.sm },
                        }}
                    />
                )}

                <TableContainer sx={{ overflowX: 'auto' }}>
                    <Table size="small">
                        <TableHead>
                            <TableRow>
                                <TableCell padding="checkbox" />
                                <TableCell sx={{ width: 180 }}>Time</TableCell>
                                <TableCell sx={{ width: 110 }}>Verdict</TableCell>
                                <TableCell sx={{ width: 140 }}>Phase</TableCell>
                                <TableCell sx={{ width: 150 }}>Scenario</TableCell>
                                <TableCell sx={{ width: 150 }}>Policy Input</TableCell>
                                <TableCell>Summary</TableCell>
                            </TableRow>
                        </TableHead>
                        <TableBody>
                            {filteredEntries.length === 0 ? (
                                <TableRow>
                                    <TableCell colSpan={7} align="center" sx={tableEmptySx}>
                                        <HistoryIcon sx={{ fontSize: iconSize.display, color: 'text.disabled', mb: 1 }} />
                                        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                            {entries.length === 0 ? 'No Guardrails events recorded yet.' : 'No events match the current filters.'}
                                        </Typography>
                                    </TableCell>
                                </TableRow>
                            ) : (
                                pagedEntries.map((entry, pageIndex) => {
                                    // Expand state is keyed by position in the
                                    // filtered list, so it survives page changes.
                                    const index = pageStart + pageIndex;
                                    const entrySummary = entry.block_message || entry.preview || entry.command_name || '-';
                                    const inputLabel = entry.command_name || compactList(entry.alias_hits);
                                    return (
                                        <Fragment key={`${entry.time}-${index}`}>
                                            <TableRow hover sx={{ cursor: 'pointer' }} onClick={() => toggleRow(index)}>
                                                <TableCell padding="checkbox">
                                                    <IconButton
                                                        size="small"
                                                        aria-label={expandedRows.has(index) ? 'Collapse event details' : 'Expand event details'}
                                                    >
                                                        {expandedRows.has(index) ? <KeyboardArrowUp /> : <KeyboardArrowDown />}
                                                    </IconButton>
                                                </TableCell>
                                                <TableCell sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>
                                                    {formatTimestamp(entry.time)}
                                                </TableCell>
                                                <TableCell>
                                                    <Tag
                                                        label={entry.verdict}
                                                        tone={verdictColor(entry.verdict)}
                                                        look={entry.verdict === 'allow' ? 'outline' : 'soft'}
                                                        sx={{ textTransform: 'capitalize' }}
                                                    />
                                                </TableCell>
                                                <TableCell sx={{ fontSize: fontSizes.md }}>{entry.phase || '-'}</TableCell>
                                                <TableCell sx={{ fontSize: fontSizes.md }}>{entry.scenario || '-'}</TableCell>
                                                <TableCell sx={{ fontSize: fontSizes.md, color: 'text.secondary' }}>{inputLabel}</TableCell>
                                                <TableCell sx={{ fontSize: fontSizes.md }}>
                                                    <Typography
                                                        variant="body2"
                                                        sx={{
                                                            fontSize: fontSizes.md,
                                                            display: '-webkit-box',
                                                            WebkitLineClamp: 1,
                                                            WebkitBoxOrient: 'vertical',
                                                            overflow: 'hidden',
                                                            wordBreak: 'break-word',
                                                        }}
                                                    >
                                                        {entrySummary}
                                                    </Typography>
                                                </TableCell>
                                            </TableRow>
                                            <TableRow>
                                                <TableCell colSpan={7} sx={{ p: 0, border: 'none' }}>
                                                    <Collapse in={expandedRows.has(index)} timeout="auto" unmountOnExit>
                                                        <Box sx={{ px: 2, py: 2, bgcolor: 'action.hover', borderRadius: radius.card }}>
                                                            <Stack spacing={2}>
                                                                <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
                                                                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                                                        provider: {entry.provider || 'unknown'}
                                                                    </Typography>
                                                                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                                                        model: {entry.model || 'unknown'}
                                                                    </Typography>
                                                                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                                                        direction: {entry.direction || 'unknown'}
                                                                    </Typography>
                                                                </Stack>

                                                                {entry.block_message && (
                                                                    <Box>
                                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                                            Message
                                                                        </Typography>
                                                                        <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                                                                            {entry.block_message}
                                                                        </Typography>
                                                                    </Box>
                                                                )}

                                                                {entry.preview && (
                                                                    <Box>
                                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                                            Preview
                                                                        </Typography>
                                                                        <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                                                                            {entry.preview}
                                                                        </Typography>
                                                                    </Box>
                                                                )}

                                                                {entry.alias_hits && entry.alias_hits.length > 0 && (
                                                                    <Box>
                                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                                            Alias Hits
                                                                        </Typography>
                                                                        <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: 'wrap', mt: 0.75 }}>
                                                                            {entry.alias_hits.map((alias) => (
                                                                                <Tag key={alias} label={alias} look="outline" size="lg" />
                                                                            ))}
                                                                        </Stack>
                                                                    </Box>
                                                                )}

                                                                {entry.reasons && entry.reasons.length > 0 && (
                                                                    <Box>
                                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                                            Matched Policies
                                                                        </Typography>
                                                                        <Stack spacing={0.75} sx={{ mt: 0.75 }}>
                                                                            {entry.reasons.map((reason, reasonIndex) => (
                                                                                <Typography
                                                                                    key={`${reason.policy_id || 'reason'}-${reasonIndex}`}
                                                                                    variant="body2"
                                                                                    sx={{ color: 'text.secondary' }}
                                                                                >
                                                                                    {(reason.policy_name || reason.policy_id || 'Policy') + ': ' + (reason.reason || 'matched')}
                                                                                </Typography>
                                                                            ))}
                                                                        </Stack>
                                                                    </Box>
                                                                )}
                                                            </Stack>
                                                        </Box>
                                                    </Collapse>
                                                </TableCell>
                                            </TableRow>
                                        </Fragment>
                                    );
                                })
                            )}
                        </TableBody>
                    </Table>
                </TableContainer>
            </Paper>
            <Dialog open={clearConfirmOpen} onClose={() => setClearConfirmOpen(false)} disableRestoreFocus>
                <DialogTitle>Clear Event History</DialogTitle>
                <DialogContent>
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                        This will remove all local Guardrails event history.
                    </Typography>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setClearConfirmOpen(false)}>Cancel</Button>
                    <Button color="error" variant="contained" onClick={handleClear}>Clear</Button>
                </DialogActions>
            </Dialog>
        </>
    );
};

export default EventsSection;

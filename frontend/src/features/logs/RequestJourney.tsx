import { Box, Chip, Collapse, Stack, Typography } from '@mui/material';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import CopyIconButton from '@tingly/ui/components/CopyIconButton';
import type { ModelRequestDetail, ModelRequestEvent } from './AILogViewer';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { alpha } from '@mui/material/styles';
import { radius } from '@tingly/ui/theme/radius';
import { DisclosureChevron } from '@tingly/projects/disclosure';
import { container } from '@tingly/ui/theme/responsive';

// RequestJourney is the single answer to "how did this request go".
//
// It replaces what used to be two parallel accounts of the same story (a trace
// waterfall plus a raw event timeline) that the reader had to join in their
// head — see .design/ux-principles.md §1.
//
// Everything the request produced — measured trace stages and log lines alike
// — is rendered as ONE row shape, in time order:
//
//     [KIND]  name        detail                    → result      12 ms
//
// The kind badge carries what the record is, so subordination never needs an
// indentation ladder; time order already puts a stage's log lines directly
// under it. One shape means one way to read the list and one way to open a
// detail, instead of the four the page used to mix (table row, stage row,
// annotation sub-line, attribute dump).
//
// Stage rows open by default — their timings and attributes are the point of
// opening a request, and a second click to reach them was easy to miss. Log
// rows stay folded (there can be many). Every expandable row carries the shared
// disclosure chevron, and a row the reader toggled keeps that choice across
// refreshes (keyed by span id / event content, so refreshed data never resets it).
//
// It degrades on purpose: with tracing off (or the trace evicted from the
// in-memory ring) the log rows stand alone — same shape, minus the timings.

export interface TraceSpan {
    trace_id: string;
    span_id: string;
    parent_span_id?: string;
    name: string;
    kind?: string;
    start_time: string;
    end_time: string;
    status_code?: string;
    status_message?: string;
    attributes?: Record<string, string>;
}

export interface TraceDetail {
    trace_id: string;
    spans: TraceSpan[];
    dropped_spans?: number;
}

type RowTone = 'ok' | 'error' | 'warning' | 'plain';

// One row per record. `stage` rows come from trace spans and carry a measured
// duration; `log` rows come from the pipeline's log lines and do not.
interface JourneyRow {
    key: string;
    kind: 'request' | 'stage' | 'log';
    name: string;
    detail: string;
    // The request row's detail is the protocol and model route: it wraps instead of truncating.
    wrapDetail?: boolean;
    result?: string;
    tone: RowTone;
    start: number;
    durationMs?: number;
    // Full payload, rendered the same way whatever the row is.
    payload: [string, string][];
    // Smart routing's rule-by-rule evaluation: the one payload with real
    // structure, kept structured but shown inside the same detail panel.
    rules?: RoutingRule[];
    matchedRule?: number;
}

interface RoutingRule {
    rule_index: number;
    description?: string;
    matched?: boolean;
    ops?: { position?: string; operation?: string; reason?: string }[];
}

interface RequestJourneyProps {
    request?: ModelRequestDetail;
    events: ModelRequestEvent[];
    traceId?: string;
    getTrace: (traceId: string) => Promise<TraceDetail | null>;
}

const formatDuration = (ms: number): string =>
    ms >= 1000 ? `${(ms / 1000).toFixed(2)} s` : `${Math.round(ms)} ms`;

// Log fields carry raw Go values — a logrus duration is nanoseconds, which
// reads as an unexplained 10-digit number unless converted here.
const formatFieldValue = (key: string, value: unknown): string => {
    if (typeof value === 'number') {
        if (key.endsWith('_ns')) return formatDuration(value / 1e6);
        if (key.endsWith('_ms')) return formatDuration(value);
    }
    if (key === 'latency' && typeof value === 'number') return formatDuration(value / 1e6);
    if (typeof value === 'object' && value !== null) return JSON.stringify(value, null, 2);
    return String(value);
};

const isErrorLevel = (level: string) => level === 'error' || level === 'fatal' || level === 'panic';

type TimedSpan = TraceSpan & { start: number; end: number };

const timed = (span: TraceSpan): TimedSpan => ({
    ...span,
    start: new Date(span.start_time).getTime(),
    end: new Date(span.end_time).getTime(),
});

// Presentation for the span names the gateway emits. Anything unrecognized
// falls through to its raw span name rather than being hidden.
// "Who to whom" in one line: the client's protocol and requested model, then the
// protocol and model the provider served it with. The provider's name stays out
// of the row (it can be long) and is in the opened details. Attributes the
// backend did not record are skipped, down to the bare model route.
const describeRoute = (attrs: Record<string, string>): string => {
    const requested = attrs['gen_ai.request.model'];
    const served = attrs['gen_ai.response.model'];
    const inbound = attrs['tingly.protocol.inbound'];
    const upstream = attrs['tingly.protocol.upstream'];
    const join = (parts: (string | undefined)[]) => parts.filter(Boolean).join(' · ');
    if (!inbound && !upstream) {
        return requested && served && served !== requested ? `${requested} → ${served}` : requested || served || '';
    }
    return [join([inbound, requested]), join([upstream, served])].filter(Boolean).join('  →  ');
};

const describeSpan = (span: TimedSpan): { kind?: 'request'; name: string; detail: string; wrapDetail?: boolean } => {
    const attrs = span.attributes || {};
    const service = attrs['tingly.lb.service_id'];
    // The root span is named "{operation} {request model}" (the OTel GenAI
    // convention, which exporters rely on) — too long for the name column. Read
    // the attributes instead: the operation is the name, and the protocols and
    // models go to the detail column, where they have room.
    const operation = attrs['gen_ai.operation.name'];
    if (operation) {
        return { kind: 'request', name: operation, detail: describeRoute(attrs), wrapDetail: true };
    }
    switch (span.name) {
        case 'routing':
            return { name: 'routing', detail: [service, attrs['tingly.lb.tactic']].filter(Boolean).join('  ·  ') };
        case 'failover.attempt':
            return { name: `attempt ${attrs['tingly.failover.attempt'] || '?'}`, detail: service || '' };
        default:
            return { name: span.name, detail: '' };
    }
};

const buildRows = (events: ModelRequestEvent[], spans: TraceSpan[]): JourneyRow[] => {
    const rows: JourneyRow[] = spans.map(timed).map((span) => {
        const { kind, name, detail, wrapDetail } = describeSpan(span);
        const attrs = span.attributes || {};
        return {
            key: span.span_id,
            kind: kind ?? 'stage',
            name,
            detail,
            wrapDetail,
            result: attrs['http.response.status_code'] || span.status_message,
            tone: span.status_code === 'Error' ? 'error' : span.status_code === 'Ok' ? 'ok' : 'plain',
            start: span.start,
            durationMs: span.end - span.start,
            payload: [
                ['name', span.name], ['status', span.status_code || 'Unset'],
                ['status_message', span.status_message || ''],
                ...Object.entries(attrs).sort(([a], [b]) => a.localeCompare(b)),
            ],
        };
    });

    // Retain the HTTP envelope: it can be the sole owner of an error even
    // when routing/upstream events exist for the same request.
    events.forEach((event) => {
        const fields = event.fields || {};
        const rules = Array.isArray(fields.trace) ? (fields.trace as RoutingRule[]) : undefined;
        rows.push({
            key: `log:${JSON.stringify(event)}`,
            kind: 'log',
            name: event.stage || event.source,
            // Smart routing's message ("rule matched") says nothing the stage
            // row has not; what the reader wants is how much evaluation stands
            // behind the choice, and that there is more on click.
            detail: rules
                ? `${rules.length} routing rule${rules.length === 1 ? '' : 's'} evaluated` +
                  (typeof fields.matched_rule_index === 'number' ? ` · #${fields.matched_rule_index} matched` : ' · no match')
                : event.message,
            tone: isErrorLevel(event.level) || !!fields.error ? 'error' : event.level === 'warning' || event.level === 'warn' ? 'warning' : 'plain',
            start: new Date(event.time).getTime(),
            payload: [['message', event.message], ['time', event.time], ['level', event.level], ...Object.keys(fields)
                .sort()
                .map((k) => [k, formatFieldValue(k, fields[k])] as [string, string])] as [string, string][],
            rules,
            matchedRule: typeof fields.matched_rule_index === 'number' ? fields.matched_rule_index : -1,
        });
    });

    // Time order alone expresses the grouping: a stage's log lines fall inside
    // its window, so they land directly beneath it without any indentation.
    return rows.sort((a, b) => a.start - b.start);
};

const toneColor = (tone: RowTone): string =>
    tone === 'error' ? 'error.main' : tone === 'warning' ? 'warning.main' : 'text.secondary';

const KindBadge = ({ kind, tone }: { kind: JourneyRow['kind']; tone: RowTone }) => (
    <Chip
        size="small"
        label={kind}
        sx={{
            width: 64,
            height: 17,
            fontSize: fontSizes.micro,
            fontWeight: 600,
            letterSpacing: '0.05em',
            textTransform: 'uppercase',
            borderRadius: radius.chip,
            color: tone === 'error' ? 'error.main' : kind !== 'log' ? 'primary.main' : 'text.disabled',
            backgroundColor: (theme) => tone === 'error'
                ? alpha(theme.palette.error.main, 0.1)
                : kind !== 'log'
                    ? alpha(theme.palette.primary.main, 0.1)
                    : theme.palette.action.hover,
            '& .MuiChip-label': { px: 0 },
        }}
    />
);

// The rule-by-rule evaluation is the one payload with real structure. It stays
// structured, but inside the same panel every other row opens into.
const RoutingRules = ({ rules, matched }: { rules: RoutingRule[]; matched: number }) => (
    <>
        {rules.map((rule) => (
            <Box key={rule.rule_index}>
                <Typography
                    sx={{
                        fontFamily: fontMono,
                        fontSize: fontSizes.micro,
                        color: matched === rule.rule_index ? 'success.main' : 'text.disabled',
                    }}
                >
                    {matched === rule.rule_index ? '✓' : '·'} #{rule.rule_index} {rule.description || '(no description)'}
                </Typography>
                {rule.ops?.map((op, i) => (
                    <Typography
                        key={i}
                        sx={{ fontFamily: fontMono, fontSize: fontSizes.micro, color: 'text.disabled', pl: 2 }}
                    >
                        {op.position}.{op.operation} — {op.reason}
                    </Typography>
                ))}
            </Box>
        ))}
    </>
);

const RequestJourney = ({ request, events, traceId, getTrace }: RequestJourneyProps) => {
    const { t } = useTranslation();
    // Re-fetched whenever the log snapshot changes, so spans completed since
    // the previous snapshot show up.
    const [traceState, setTraceState] = useState<{
        id?: string;
        detail?: TraceDetail | null;
        error?: string;
    }>({});
    // A refresh keeps showing the previous timings of the same trace until the
    // new ones land; dropping them meanwhile made every stage row vanish and
    // reappear, shifting everything below it.
    const current = traceState.id === traceId;
    const trace = current ? traceState.detail : undefined;
    const traceError = current ? traceState.error : undefined;
    const [toggled, setToggled] = useState<Record<string, boolean>>({});

    useEffect(() => {
        if (!traceId) return;
        let cancelled = false;
        getTrace(traceId)
            .then((detail) => {
                if (!cancelled) setTraceState({ id: traceId, detail });
            })
            .catch((error: unknown) => {
                if (!cancelled) setTraceState({ id: traceId, error: error instanceof Error ? error.message : 'Failed to load trace' });
            });
        return () => {
            cancelled = true;
        };
    }, [traceId, getTrace, events]);

    const rows = useMemo(() => buildRows(events, trace?.spans ?? []), [events, trace]);

    const copyValue = JSON.stringify({
        ...request,
        events,
        trace_id: traceId,
        trace,
        ...(traceError ? { trace_error: traceError } : {}),
    }, null, 2);

    return (
        <Box
            sx={{
                display: 'grid',
                // kind · name · detail · result · duration · chevron — one grid for the
                // whole journey so every row, and every opened panel, lines up
                // on the same edges.
                gridTemplateColumns: 'auto 92px minmax(0, 1fr) fit-content(20%) 64px 16px',
                [container.below('sm')]: {
                    gridTemplateColumns: 'auto minmax(0, 1fr) fit-content(18%) 52px 16px',
                    columnGap: 0.5,
                },
                columnGap: 1,
                rowGap: 0,
                alignItems: 'center',
            }}
        >
            <Box sx={{ display: 'flex', justifyContent: 'flex-end', gridColumn: '1 / -1', minHeight: 28 }}>
                {(!traceId || trace !== undefined || traceError) && (
                    <CopyIconButton
                        value={copyValue}
                        label={t('logViewer.copyDetails', { defaultValue: 'Copy full log' })}
                        copiedLabel={t('common.copied', { defaultValue: 'Copied' })}
                    />
                )}
            </Box>
            {rows.length === 0 && !traceError && (
                <Typography variant="body2" sx={{ gridColumn: '1 / -1', color: 'text.secondary', fontStyle: 'italic' }}>
                    Nothing recorded for this request.
                </Typography>
            )}
            {rows.map((row) => {
                const expandable = row.payload.length > 0 || !!row.rules;
                const open = expandable && (toggled[row.key] ?? row.kind !== 'log');
                const cellSx = {
                    py: 0.25,
                    cursor: expandable ? 'pointer' : 'default',
                };
                const onClick = () => expandable && setToggled((prev) => ({ ...prev, [row.key]: !open }));
                const cell = { onClick, sx: cellSx };

                return (
                    <Box key={row.key} sx={{ gridColumn: '1 / -1', display: 'grid', gridTemplateColumns: 'subgrid', alignItems: 'center' }}>
                        <Box {...cell} sx={{ ...cellSx, display: 'flex' }}>
                            <KindBadge kind={row.kind} tone={row.tone} />
                        </Box>
                        <Box
                            {...cell}
                            role={expandable ? 'button' : undefined}
                            tabIndex={expandable ? 0 : undefined}
                            aria-expanded={expandable ? open : undefined}
                            onKeyDown={expandable ? (e) => {
                                if (e.key === 'Enter' || e.key === ' ') {
                                    e.preventDefault();
                                    onClick();
                                }
                            } : undefined}
                        >
                            <Typography
                                sx={{
                                    fontFamily: fontMono,
                                    fontSize: fontSizes.sm,
                                    fontWeight: 500,
                                    color: row.kind !== 'log' ? 'text.primary' : 'text.secondary',
                                    whiteSpace: 'nowrap',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                }}
                            >
                                {row.name}
                            </Typography>
                        </Box>
                        <Box {...cell} sx={{
                            ...cellSx, minWidth: 0,
                            [container.below('sm')]: { gridColumn: '1 / -1', order: 1 },
                        }}>
                            <Typography
                                title={row.detail}
                                sx={{
                                    fontFamily: fontMono,
                                    fontSize: fontSizes.micro,
                                    color: toneColor(row.tone),
                                    ...(row.wrapDetail
                                        ? { whiteSpace: 'normal', overflowWrap: 'anywhere' }
                                        : { whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }),
                                    [container.below('md')]: { whiteSpace: 'normal', overflowWrap: 'anywhere' },
                                }}
                            >
                                {row.detail}
                            </Typography>
                        </Box>
                        <Box {...cell}>
                            {row.result && (
                                <Typography
                                    sx={{
                                        fontFamily: fontMono,
                                        fontSize: fontSizes.micro,
                                        color: row.tone === 'error' ? 'error.main' : 'text.secondary',
                                        overflowWrap: 'anywhere',
                                    }}
                                >
                                    → {row.result}
                                </Typography>
                            )}
                        </Box>
                        <Box {...cell}>
                            <Typography
                                sx={{ fontFamily: fontMono, fontSize: fontSizes.micro, color: 'text.disabled', textAlign: 'right' }}
                            >
                                {row.durationMs != null ? formatDuration(row.durationMs) : ''}
                            </Typography>
                        </Box>
                        <Box {...cell} sx={{ ...cellSx, display: 'flex', color: 'text.disabled' }}>
                            {expandable && <DisclosureChevron open={open} fontSize={14} />}
                        </Box>

                        {/* One detail panel shape for every row, aligned under
                            the detail column rather than starting a new indent. */}
                        <Box sx={{ gridColumn: '3 / -1', [container.below('sm')]: { gridColumn: '1 / -1', order: 2 } }}>
                            <Collapse in={open} timeout="auto" unmountOnExit>
                                <Stack spacing={0} sx={{ py: 0.5 }}>
                                    {row.rules && <RoutingRules rules={row.rules} matched={row.matchedRule ?? -1} />}
                                    {row.payload.map(([k, v], i) => (
                                        <Typography
                                            key={`${k}:${i}`}
                                            sx={{ fontFamily: fontMono, fontSize: fontSizes.micro, color: k === 'error' ? 'error.main' : 'text.secondary', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
                                        >
                                            {k}={v}
                                        </Typography>
                                    ))}
                                </Stack>
                            </Collapse>
                        </Box>
                    </Box>
                );
            })}

            {trace === null && traceId && (
                <Typography key="missing" variant="caption" sx={{ gridColumn: '2 / -1', color: 'text.disabled', fontStyle: 'italic' }}>
                    Stage timings unavailable — this trace is no longer in the in-memory buffer.
                </Typography>
            )}
            {traceError && <Typography variant="caption" sx={{ gridColumn: '1 / -1', color: 'error.main' }}>Failed to load stage timings: {traceError}</Typography>}
            {!!trace?.dropped_spans && <Typography variant="caption" sx={{ gridColumn: '1 / -1', color: 'warning.main' }}>{trace.dropped_spans} spans were dropped; stage timings are incomplete.</Typography>}
        </Box>
    );
};

export default RequestJourney;

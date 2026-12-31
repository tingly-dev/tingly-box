import { memo, useRef, type ReactNode } from 'react';
import { Box, IconButton, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useCopyFeedback } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { Check, ContentCopy, ErrorOutline } from '@tingly/ui/icons';
import { markdownTableSx } from './conversationStyles';
import { tableToMarkdown } from './tableToMarkdown';

/** A table in a reply, in its own card with a copy button in a header row.
 * The button sits above the table rather than inside it, so it stays put when
 * a wide table scrolls sideways. Copying yields a Markdown table rebuilt from
 * the rendered cells (see tableToMarkdown) — the source Markdown, not the
 * flattened visible text. */
export const TableBlock = memo(function TableBlock({ children }: { children?: ReactNode }) {
    const { t } = useTranslation();
    const { copied, failed, copy } = useCopyFeedback();
    const table = useRef<HTMLTableElement>(null);
    const label = t('projects.transcript.copyTable', {defaultValue: 'Copy table'});
    const done = t('projects.transcript.codeCopied', {defaultValue: 'Copied'});
    const error = t('projects.transcript.copyFailed', {defaultValue: 'Could not copy'});
    return (
        <Box sx={{ position: 'relative', my: 1.5, border: 1, borderColor: 'divider', borderRadius: radius.row, overflow: 'hidden' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', px: 1.5, py: 0.25, bgcolor: 'action.hover', fontSize: fontSizes.sm, color: 'text.secondary' }}>
                <span>{t('projects.transcript.table', {defaultValue: 'Table'})}</span>
                <Tooltip title={copied ? done : failed ? error : label}>
                    <IconButton
                        size="small"
                        aria-label={copied ? done : failed ? error : label}
                        data-copy-state={copied ? 'copied' : failed ? 'failed' : 'idle'}
                        onClick={() => { if (table.current) void copy(tableToMarkdown(table.current)); }}
                        sx={{ color: copied ? 'success.main' : failed ? 'error.main' : 'text.secondary' }}
                    >
                        {copied ? <Check fontSize="inherit" color="success" /> : failed ? <ErrorOutline fontSize="inherit" color="error" /> : <ContentCopy fontSize="inherit" />}
                    </IconButton>
                </Tooltip>
            </Box>
            {/* The card owns the spacing. The table fills the card and its cells
                wrap (see markdownTableSx); the box only scrolls sideways as a
                fallback when the columns' minimum widths exceed the card. The
                inline styles override the shared `& table { display:block;
                overflow-x:auto }` of the prose styles. */}
            <Box sx={{ overflowX: 'auto', ...markdownTableSx }}>
                <table
                    ref={table}
                    style={{ display: 'table', overflowX: 'visible', width: '100%', borderCollapse: 'collapse', marginTop: 0, marginBottom: 0 }}
                >
                    {children}
                </table>
            </Box>
        </Box>
    );
});

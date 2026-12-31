// The highlighted code block behind CodeBlock.tsx, in its own
// chunk with the highlighter (prism): fetched when a page first shows code.
import { useId, useLayoutEffect, useRef, useState } from 'react';
import { Box, ButtonBase, IconButton, Tooltip, useTheme } from '@mui/material';
import { Highlight, themes } from 'prism-react-renderer';
import { useTranslation } from 'react-i18next';
import { Check, ContentCopy, ErrorOutline, ExpandMore } from '@tingly/ui/icons';
import { useCopyFeedback } from '@tingly/ui';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatFade, chatLeading, chatRow, chatScroll } from './chatTokens';

/** A fenced code block: highlighted, with a copy button. On a phone a long
 * block is height-capped, with its own 展开/收起 row inside the box; the copy
 * icon sits on the right of the header (short) or of that row (long), matching
 * the desktop header's icon. */
export default function CodeBlockView({ code, language }: { code: string; language: string }) {
    const theme = useTheme();
    const { t } = useTranslation();
    const phone = usePhoneShell();
    const { copied, failed, copy } = useCopyFeedback();
    const pre = useRef<HTMLDivElement>(null);
    const bodyId = useId();
    const [overflows, setOverflows] = useState(false);
    const [open, setOpen] = useState(false);
    useLayoutEffect(() => {
        if (!phone) return;
        const el = pre.current;
        if (!el || open) return;
        const measure = () => setOverflows(el.scrollHeight > el.clientHeight + 1);
        measure();
        if (typeof ResizeObserver === 'undefined') return;
        const observer = new ResizeObserver(measure);
        observer.observe(el);
        return () => observer.disconnect();
    }, [phone, open, code]);
    // The cap itself is what makes the block measurable: apply it whenever the
    // phone shows a collapsed block, then the effect finds whether it overflows.
    const capping = phone && !open;
    const footer = phone && (overflows || open);
    const copyButton = (
        <Tooltip title={copied ? t('projects.transcript.codeCopied', {defaultValue: 'Copied'}) : failed ? t('projects.transcript.copyFailed', {defaultValue: 'Could not copy'}) : t('projects.transcript.codeCopy', {defaultValue: 'Copy'})}>
            <IconButton
                size="small"
                onClick={() => copy(code)}
                aria-label={copied ? t('projects.transcript.codeCopied', {defaultValue: 'Copied'}) : failed ? t('projects.transcript.copyFailed', {defaultValue: 'Could not copy'}) : t('projects.transcript.codeCopy', {defaultValue: 'Copy'})}
                data-copy-state={copied ? 'copied' : failed ? 'failed' : 'idle'}
                sx={{ color: copied ? 'success.main' : failed ? 'error.main' : 'text.secondary' }}
            >
                {copied ? <Check fontSize="inherit" color="success" /> : failed ? <ErrorOutline fontSize="inherit" color="error" /> : <ContentCopy fontSize="inherit" />}
            </IconButton>
        </Tooltip>
    );
    return (
        <Box sx={{ position: 'relative', my: 1.5, borderRadius: radius.row, border: 1, borderColor: 'divider', overflow: 'hidden' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', px: 1.5, py: 0.25, bgcolor: 'action.hover', fontSize: fontSizes.sm, color: 'text.secondary' }}>
                <span>{language || 'text'}</span>
                {(!phone || !footer) && copyButton}
            </Box>
            <Highlight code={code} language={language || 'text'} theme={theme.palette.mode === 'dark' ? themes.vsDark : themes.github}>
                {({ style, tokens, getLineProps, getTokenProps }) => (
                    <Box ref={pre} id={bodyId} component="pre" sx={{
                        m: 0, p: 1.5, overflowX: 'auto', fontSize: fontSizes.base, lineHeight: chatLeading.code, whiteSpace: 'pre', wordBreak: 'normal',
                        ...(capping && {
                            maxHeight: chatScroll.codePhone,
                            overflowY: 'hidden',
                            WebkitMaskImage: (t: typeof theme) => `linear-gradient(to bottom, ${t.palette.common.black} calc(100% - ${chatFade.code}px), transparent)`,
                            maskImage: (t: typeof theme) => `linear-gradient(to bottom, ${t.palette.common.black} calc(100% - ${chatFade.code}px), transparent)`,
                        }),
                    }} style={{ ...style, background: 'transparent', whiteSpace: 'pre', wordBreak: 'normal' }}>
                        {tokens.map((line, i) => (
                            <div key={i} {...getLineProps({ line })}>
                                {line.map((token, key) => <span key={key} {...getTokenProps({ token })} />)}
                            </div>
                        ))}
                    </Box>
                )}
            </Highlight>
            {footer && (
                <Box sx={{ display: 'flex', alignItems: 'center', minHeight: chatRow.touch, px: 1.5, borderTop: 1, borderColor: 'divider', bgcolor: 'background.paper' }}>
                    <ButtonBase onClick={() => setOpen((value) => !value)} aria-expanded={open} aria-controls={bodyId} sx={{ minHeight: chatRow.touch, gap: 0.75, color: 'primary.main', fontSize: fontSizes.sm, fontWeight: fontWeights.semibold }}>
                        {open
                            ? t('projects.transcript.collapseCode', {defaultValue: 'Collapse code'})
                            : t('projects.transcript.expandCode', {defaultValue: 'Show full code'})}
                        <ExpandMore sx={{ fontSize: iconSize.sm, transform: open ? 'rotate(180deg)' : 'none' }} />
                    </ButtonBase>
                    <Box sx={{ flex: 1 }} />
                    {copyButton}
                </Box>
            )}
        </Box>
    );
}

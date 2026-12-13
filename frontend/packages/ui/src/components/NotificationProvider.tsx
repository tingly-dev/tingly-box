/**
 * NotificationProvider renders the global, antd-style notification stack.
 *
 * Mount it once near the app root. Notifications are pushed through the
 * `useNotify` hook or the `notify` singleton (see utils/notify.ts) — callers
 * never need to wire notification state into their own components.
 */
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { Alert, AlertTitle, Box, ButtonBase, Collapse, IconButton, Link, Slide } from '@mui/material';
import { ArrowForward, Close } from '../icons';
import { CopyIconButton } from './CopyIconButton';
import {
  type NotifyItem,
  dismissNotify,
  getNotifyItems,
  subscribeNotify,
} from '../utils/notify';
import { radius } from '../theme/radius';
import { fontSizes } from '../theme/fonts';

const EXIT_TRANSITION_MS = 200;

// Above this, a toast collapses behind a "Show more" toggle instead of
// dumping its full text in the user's face.
const LONG_MESSAGE_CHARS = 200;
const COLLAPSED_LINES = 3;

function isLongMessage(message: string): boolean {
  return message.length > LONG_MESSAGE_CHARS || message.split('\n').length > COLLAPSED_LINES;
}

function useNotifyItems(): NotifyItem[] {
  return useSyncExternalStore(subscribeNotify, getNotifyItems, getNotifyItems);
}

function NotificationToast({ item }: { item: NotifyItem }) {
  const [open, setOpen] = useState(false);
  const [paused, setPaused] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const removeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Trigger the enter transition once mounted.
  useEffect(() => {
    setOpen(true);
  }, []);

  useEffect(() => {
    return () => {
      if (removeTimerRef.current) clearTimeout(removeTimerRef.current);
    };
  }, []);

  const handleClose = () => {
    setOpen(false);
    if (removeTimerRef.current) clearTimeout(removeTimerRef.current);
    removeTimerRef.current = setTimeout(() => dismissNotify(item.id), EXIT_TRANSITION_MS);
  };

  // Auto-dismiss after the item's duration (0 keeps it until closed manually).
  useEffect(() => {
    if (paused || item.duration <= 0) return;
    const timer = setTimeout(handleClose, item.duration);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [item.duration, paused]);

  const isError = item.severity === 'error';
  // What lands on the clipboard when the user copies an error for a report.
  const reportText = item.title ? `${item.title}\n${item.message}` : item.message;
  const long = isLongMessage(item.message);

  const action = item.action;
  return (
    <Collapse in={open} appear>
      <Box sx={{ mb: 1.5 }}
        onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)}
        onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}
      >
        <Slide direction="left" in={open} appear>
          {action ? (
            <Box role="status" sx={{ display: 'flex', alignItems: 'stretch', bgcolor: 'background.paper',
              borderRadius: radius.card, boxShadow: 4, overflow: 'hidden', borderLeft: 3, borderColor: `${item.severity}.main` }}>
              <ButtonBase
                title={action.label}
                disabled={!open}
                onClick={() => { handleClose(); action.onClick(); }}
                sx={{ flex: 1, minWidth: 0, px: 1.75, py: 1.5, gap: 1, textAlign: 'left', justifyContent: 'space-between',
                  '&:hover': { bgcolor: 'action.hover' },
                  '&.Mui-focusVisible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: -2 } }}
              >
                <Box component="span" sx={{ minWidth: 0, overflowWrap: 'anywhere', typography: 'body2' }}>
                  <Box component="span" sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', fontWeight: 600, color: 'text.primary' }}>{item.title}</Box>
                  <Box component="span" sx={{ display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden', color: 'text.secondary', mt: 0.5 }}>{item.message}</Box>
                </Box>
                <ArrowForward fontSize="small" color="primary" />
              </ButtonBase>
              <IconButton aria-label={action.closeLabel} onClick={handleClose} sx={{ alignSelf: 'center', width: 44, height: 44 }}>
                <Close fontSize="small" />
              </IconButton>
            </Box>
          ) : (
            <Alert
              severity={item.severity}
              variant="standard"
              onClose={isError ? undefined : handleClose}
              action={
                isError ? (
                  <>
                    <CopyIconButton
                      value={reportText}
                      label="Copy for report"
                      copiedLabel="Copied"
                      color="inherit"
                      copiedColor="inherit"
                      aria-label="copy error"
                    />
                    <IconButton
                      aria-label="close"
                      color="inherit"
                      size="small"
                      onClick={handleClose}
                    >
                      <Close fontSize="small" />
                    </IconButton>
                  </>
                ) : undefined
              }
              sx={{
                width: '100%',
                alignItems: 'flex-start',
                bgcolor: 'background.paper',
                boxShadow: 3,
                borderLeft: 3,
                borderColor: `${item.severity}.main`,
                '& .MuiAlert-message': { overflowWrap: 'anywhere', minWidth: 0 },
              }}
            >
              {item.title && <AlertTitle sx={{ fontWeight: 600 }}>{item.title}</AlertTitle>}
              <Box
                sx={
                  long && !expanded
                    ? {
                        display: '-webkit-box',
                        WebkitLineClamp: COLLAPSED_LINES,
                        WebkitBoxOrient: 'vertical',
                        overflow: 'hidden',
                      }
                    : { whiteSpace: 'pre-wrap' }
                }
              >
                {item.message}
              </Box>
              {long && (
                <Link
                  component="button"
                  type="button"
                  color="inherit"
                  underline="always"
                  onClick={() => setExpanded((v) => !v)}
                  sx={{ fontSize: fontSizes.sm, mt: 0.5, display: 'block', opacity: 0.85 }}
                >
                  {expanded ? 'Show less' : 'Show more'}
                </Link>
              )}
            </Alert>
          )}
        </Slide>
      </Box>
    </Collapse>
  );
}

function NotificationStack() {
  const items = useNotifyItems();
  if (items.length === 0) return null;
  return (
    <Box
      sx={{
        position: 'fixed',
        top: { xs: 'calc(env(safe-area-inset-top, 0px) + 10px)', sm: 24 },
        right: { xs: 10, sm: 24 },
        zIndex: (theme) => theme.zIndex.snackbar + 1,
        width: { xs: 'calc(100% - 20px)', sm: 'calc(100% - 48px)' },
        maxWidth: 400,
        display: 'flex',
        flexDirection: 'column',
        pointerEvents: 'none',
        '& > *': { pointerEvents: 'auto' },
      }}
    >
      {items.map((item) => (
        <NotificationToast key={item.revision} item={item} />
      ))}
    </Box>
  );
}

export function NotificationProvider({ children }: { children: ReactNode }) {
  return (
    <>
      {children}
      <NotificationStack />
    </>
  );
}

export default NotificationProvider;

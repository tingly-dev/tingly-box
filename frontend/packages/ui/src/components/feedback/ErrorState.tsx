import { Alert, Button } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';

export interface ErrorStateProps {
  children: ReactNode;
  /** Shows a Retry button. Callers translate `retryLabel`; this package has no i18n. */
  onRetry?: () => void;
  retryLabel?: ReactNode;
  /** Disables Retry while the retry is in flight. */
  retrying?: boolean;
  /** `warning` for a region that stays usable without its data (a chart's history); default `error`. */
  severity?: 'error' | 'warning';
  sx?: SxProps<Theme>;
}

/** A region that failed to load: the message, and a Retry when the load can be repeated. */
export default function ErrorState({ children, onRetry, retryLabel = 'Retry', retrying, severity = 'error', sx }: ErrorStateProps) {
  return (
    <Alert
      severity={severity}
      action={onRetry && <Button color="inherit" size="small" disabled={retrying} onClick={onRetry}>{retryLabel}</Button>}
      sx={sx}
    >
      {children}
    </Alert>
  );
}

import { Box, CircularProgress } from '@mui/material';
import { pageState } from '../../theme/page';

export interface LoadingStateProps {
  /** `page`: fills a page's height. `block`: a card or list that is still loading. */
  variant?: 'page' | 'block';
  /** Override the `page` variant's height. */
  minHeight?: number | string;
  label?: string;
}

/** The one spinner block for "this region is loading" (use a skeleton when the layout is known). */
export default function LoadingState({ variant = 'page', minHeight = pageState.loadingMinHeight, label = 'Loading' }: LoadingStateProps) {
  return (
    <Box
      role="status"
      aria-label={label}
      sx={{
        display: 'flex',
        justifyContent: 'center',
        alignItems: 'center',
        ...(variant === 'page' ? { minHeight } : { py: pageState.loadingBlockPy }),
      }}
    >
      <CircularProgress aria-hidden="true" />
    </Box>
  );
}

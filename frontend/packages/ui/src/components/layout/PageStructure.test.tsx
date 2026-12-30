import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import PageContainer from './PageContainer';
import PageSection from './PageSection';
import PageToolbar from './PageToolbar';
import LoadingState from '../feedback/LoadingState';
import ErrorState from '../feedback/ErrorState';
import { pageWidth } from '../../theme/page';

describe('page structure components', () => {
    it('caps the container at its width token', () => {
        render(<PageContainer width="form"><span>body</span></PageContainer>);
        expect(screen.getByText('body').parentElement).toHaveStyle({ maxWidth: `${pageWidth.form}px` });
    });

    it('renders a section as a titled region with its actions on the heading row', () => {
        render(<PageSection title="Chosen projects" hint="3" actions={<button>Add</button>}>content</PageSection>);
        expect(screen.getByRole('heading', { level: 2, name: 'Chosen projects' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Add' })).toBeInTheDocument();
        expect(screen.getByText('content')).toBeInTheDocument();
    });

    it('exposes the toolbar and loading status roles', () => {
        render(<><PageToolbar><button>Filter</button></PageToolbar><LoadingState variant="block" label="Loading list" /></>);
        expect(screen.getByRole('toolbar')).toBeInTheDocument();
        expect(screen.getByRole('status', { name: 'Loading list' })).toBeInTheDocument();
    });

    it('offers Retry only when the load can be repeated', () => {
        const onRetry = vi.fn();
        const { rerender } = render(<ErrorState>Boom</ErrorState>);
        expect(screen.queryByRole('button')).not.toBeInTheDocument();
        rerender(<ErrorState onRetry={onRetry} retryLabel="Try again">Boom</ErrorState>);
        fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
        expect(onRetry).toHaveBeenCalledOnce();
    });
});

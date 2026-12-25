import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { BatchPreview } from './BatchPreview';
import type { GenerationRun } from '../ImageGenPlayground.types';

vi.mock('../ThumbImage', () => ({ default: () => null }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ i18n: { language: 'en' }, t: (key: string) => key }),
}));

const run: GenerationRun = {
    id: 'mountains', endpoint: 'generations', model: 'image', createdAt: 1, prompt: 'Four seasons',
    quality: 'auto', size: 'auto', count: 4,
    images: ['winter', 'spring', 'summer', 'fall'].map(url => ({ url })),
};

it('opens the chosen image with its original request and index', () => {
    const onOpen = vi.fn();
    render(<BatchPreview run={run} onOpen={onOpen} />);
    expect(screen.getAllByRole('button')).toHaveLength(4);
    fireEvent.click(screen.getAllByRole('button')[2]);
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ runId: run.id, index: 2, src: 'summer' }));
});

it('keeps missing slots visible and counts only available results', () => {
    render(<BatchPreview run={{ ...run, images: [{ url: 'winter' }, {}, { url: 'summer' }] }} onOpen={vi.fn()} />);
    expect(screen.getAllByTestId('imagegen-slot-missing')).toHaveLength(2);
    expect(screen.getAllByRole('button')).toHaveLength(2);
    expect(screen.getByText(/2 of 4 images/)).toBeVisible();
});

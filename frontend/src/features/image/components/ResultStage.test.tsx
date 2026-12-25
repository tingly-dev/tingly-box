import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ResultStage } from './ResultStage';
import { buildGalleryTiles } from './imageGenSession';
import type { GenerationRun } from '../ImageGenPlayground.types';

vi.mock('../ThumbImage', () => ({ default: () => null }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ i18n: { language: 'en' }, t: (key: string) => key }),
}));

function setup() {
    const run: GenerationRun = {
        id: 'first', endpoint: 'generations', model: 'model', createdAt: 1, prompt: 'Sunrise',
        quality: 'auto', size: 'auto', images: [{ url: 'one' }, { url: 'two' }],
    };
    const outputs = buildGalleryTiles([run, {
        ...run, id: 'second', createdAt: 2, prompt: 'Sunset', images: [{ url: 'three' }],
    }], []).filter(tile => tile.kind === 'output');
    const actions = { onReuse: vi.fn(), onDownload: vi.fn(), onOpen: vi.fn(), onUseAsReference: vi.fn() };
    render(<ResultStage outputs={outputs} {...actions} />);
    return actions;
}

it('keeps browsing separate from reuse and targets the selected image within a batch', () => {
    const actions = setup();
    expect(screen.getByAltText('Sunset')).toHaveAttribute('src', 'three');
    fireEvent.click(screen.getAllByRole('button', { pressed: false })[1]);
    const current = screen.getByAltText('Sunrise');
    expect(current).toHaveAttribute('src', 'two');
    expect(actions.onReuse).not.toHaveBeenCalled();
    fireEvent.click(current);
    fireEvent.click(screen.getByText('playground.download'));
    fireEvent.click(screen.getByText('playground.useAsReference'));
    const selected = expect.objectContaining({ src: 'two', index: 1, runId: 'first' });
    expect(actions.onOpen).toHaveBeenCalledWith(selected);
    expect(actions.onDownload).toHaveBeenCalledWith(selected);
    expect(actions.onUseAsReference).toHaveBeenCalledWith('two');
    fireEvent.click(screen.getByText('Reuse request'));
    expect(actions.onReuse).toHaveBeenCalledWith(expect.objectContaining({ id: 'first' }));
});

it('wraps in both directions with arrow keys', () => {
    setup();
    const button = screen.getByRole('button', { name: 'Next image' });
    fireEvent.keyDown(button, { key: 'ArrowLeft' });
    expect(screen.getByAltText('Sunrise')).toHaveAttribute('src', 'two');
    fireEvent.keyDown(button, { key: 'ArrowRight' });
    expect(screen.getByAltText('Sunset')).toHaveAttribute('src', 'three');
});

it('opens tools explicitly while a click on the artwork opens the regular preview', () => {
    const actions = setup();
    fireEvent.click(screen.getByText('Editing tools'));
    fireEvent.click(screen.getByAltText('Sunset'));
    expect(actions.onOpen.mock.calls[0][0]).toEqual({ ...actions.onOpen.mock.calls[1][0], openTools: true });
    expect(actions.onOpen.mock.calls[1][0].openTools).toBeUndefined();
});

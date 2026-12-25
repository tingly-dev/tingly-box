import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Provider } from '@/types/provider';
import { inferApi } from '@/features/infer/inferApi';
import InferCustomModelCard from './InferCustomModelCard';

const warning = vi.fn();
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ warning }) }));
vi.mock('@/features/probe/useModelTestProbe', () => ({ useModelTestProbe: () => ({ result: null, openDialog: vi.fn() }) }));
vi.mock('@/features/probe/ProbeDialog', () => ({ ProbeDialog: () => null }));

afterEach(() => { cleanup(); vi.restoreAllMocks(); warning.mockReset(); });

const provider = { uuid: 'infer-llama', name: 'tingly-infer-llama', auth_type: 'infer', enabled: true } as unknown as Provider;
const card = (model: string) => {
    const onSelect = vi.fn();
    render(<InferCustomModelCard model={model} provider={provider} isSelected={false} variant="localStorage"
        onEdit={vi.fn()} onDelete={vi.fn()} onSelect={onSelect} />);
    return onSelect;
};

describe('InferCustomModelCard', () => {
    it('selects a model found on this computer, with no extra text', async () => {
        const locate = vi.spyOn(inferApi, 'locate').mockResolvedValue({ model: 'Org/Repo', found: true, installed: false, source: 'hf_cache', path: '/x.gguf' });
        const onSelect = card('Org/Repo');
        await waitFor(() => expect(screen.getByText('Org/Repo')).toBeInTheDocument());
        expect(locate).toHaveBeenCalledWith('Org/Repo', 'llama');
        expect(screen.queryByText('infer.custom.notFound')).toBeNull();
        fireEvent.click(screen.getByText('Org/Repo'));
        expect(onSelect).toHaveBeenCalledTimes(1);
    });

    it('says when a model is not on this computer and explains instead of selecting', async () => {
        vi.spyOn(inferApi, 'locate').mockResolvedValue({ model: 'nope', found: false, installed: false, error: 'no local model named "nope"', hint: 'Use a path' });
        const onSelect = card('nope');
        await waitFor(() => expect(screen.getByText('infer.custom.notFound')).toBeInTheDocument());
        fireEvent.click(screen.getByText('nope'));
        expect(onSelect).not.toHaveBeenCalled();
        expect(warning).toHaveBeenCalledWith('no local model named "nope". Use a path');
    });
});

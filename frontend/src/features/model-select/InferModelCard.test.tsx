import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Provider } from '@/types/provider';
import type { InferJob } from '@/features/infer/inferApi';
import { inferJobs } from '@/features/infer/jobStore';
import InferModelCard from './InferModelCard';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('@/features/probe/useModelTestProbe', () => ({ useModelTestProbe: () => ({ result: null, openDialog: vi.fn() }) }));
vi.mock('@/features/probe/ProbeDialog', () => ({ ProbeDialog: () => null }));

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const provider = { uuid: 'infer-llama', name: 'tingly-infer-llama', auth_type: 'infer', enabled: true } as unknown as Provider;
const job = (name: string, extra: Partial<InferJob> = {}): InferJob =>
    ({ id: `job-${name}`, name, model_id: name, state: 'running', bytes_done: 0, bytes_total: 100, started_at: '2026-12-25T00:00:00Z', ...extra });
const card = (model: string, entry: object, onClick = vi.fn()) => {
    render(<InferModelCard model={model} provider={provider} isSelected={false} onClick={onClick}
        entry={{ name: model, title: model, license: 'MIT', hardware: 'cpu', min_ram_gib: 1, recommended_ram_gib: 2, total_bytes: 1024 ** 3, ram: 'ok', ...entry }} />);
    return onClick;
};

describe('InferModelCard', () => {
    it('is a plain card that selects once the model is installed', () => {
        const onClick = card('ready-model', { installed: 'ready-model' });
        expect(screen.queryByText('infer.card.notInstalled')).toBeNull();
        fireEvent.click(screen.getByText('ready-model'));
        expect(onClick).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('says a model is not installed and installs it from a second dialog, then selects it', async () => {
        const install = vi.spyOn(inferJobs, 'install').mockResolvedValue(job('new-model'));
        let finish: ((j: InferJob) => void) | undefined;
        vi.spyOn(inferJobs, 'onFinish').mockImplementation((l) => { finish = l; return () => {}; });
        const onClick = card('new-model', {});
        expect(screen.getByText('infer.card.notInstalled')).toBeInTheDocument();
        fireEvent.click(screen.getByText('new-model'));
        expect(onClick).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'infer.card.install' })); });
        expect(install).toHaveBeenCalledWith('new-model');
        // The install ends while the dialog is open: the model is selected.
        act(() => { finish?.(job('new-model', { state: 'succeeded' })); });
        expect(onClick).toHaveBeenCalledTimes(1);
    });

    it('warns in the dialog when the model may not fit in memory', () => {
        card('big-model', { ram: 'insufficient' });
        fireEvent.click(screen.getByText('big-model'));
        expect(screen.getByText('infer.dialog.tooLarge')).toBeInTheDocument();
    });

    it('offers Resume for a paused install and Retry with the reason for a failed one', () => {
        inferJobs.track(job('paused-model', { state: 'canceled', bytes_done: 10 }));
        inferJobs.track(job('failed-model', { state: 'failed', error: { code: 'network', message: 'Could not reach Hugging Face' } }));
        card('paused-model', {});
        expect(screen.getByText('infer.card.paused')).toBeInTheDocument();
        fireEvent.click(screen.getByText('paused-model'));
        expect(screen.getByRole('button', { name: 'infer.card.resume' })).toBeInTheDocument();
        cleanup();
        card('failed-model', {});
        fireEvent.click(screen.getByText('failed-model'));
        expect(screen.getByText('Could not reach Hugging Face')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'infer.card.retry' })).toBeInTheDocument();
    });
});

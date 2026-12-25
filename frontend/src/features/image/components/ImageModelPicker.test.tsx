import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import ImageModelPicker from './ImageModelPicker';
import { api } from '@/services/api';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('@/features/scenario/hooks/useTemplatePageRules', () => ({ resolveRuleName: (name: string) => name }));
vi.mock('@/features/model-select/ModelSelectDialog', () => ({ default: () => null }));
vi.mock('@/services/api', () => {
    const api = {
        getProviders: async () => ({ success: true, data: [
            { uuid: 'or', name: 'Router', enabled: true, api_base: 'https://openrouter.ai/api/v1/' },
            { uuid: 'off', name: 'Disabled', enabled: false, api_base: 'https://openrouter.ai/api/v1' },
            { uuid: 'ali', name: 'Ali', enabled: true, api_base_openai: 'https://ws.cn-beijing.maas.aliyuncs.com/compatible-mode/v1' },
            { uuid: 'plan', name: 'Plan', enabled: true, api_base: 'https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1' },
        ] }),
        getProviderCatalogs: async () => ({ success: true, data: {
            'openrouter-ai': { id: 'openrouter-ai', name: 'OpenRouter', base_url_openai: 'https://openrouter.ai/api/v1', image_models: ['google/gemini-3-pro-image'] },
            'dashscope-cn': { id: 'dashscope-cn', name: 'DashScope', base_url_openai: 'https://dashscope.aliyuncs.com/compatible-mode/v1', image_models: ['wan2.6-t2i'] },
            'dashscope-cn-token': { id: 'dashscope-cn-token', name: 'Token', base_url_openai: 'https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1', image_models: ['wan2.7-image'] },
        } }),
        createRule: vi.fn(async () => ({ success: true, data: { request_model: 'created' } })),
    };
    return { api, default: api };
});

afterEach(cleanup);

it('offers catalog models before any rules exist and creates only the chosen pair', async () => {
    const onChange = vi.fn();
    const reload = vi.fn(async () => {});
    render(<ImageModelPicker rules={[]} value="" onChange={onChange} onRulesReload={reload} showNotification={vi.fn()} />);
    fireEvent.mouseDown(await screen.findByRole('combobox'));
    expect(screen.getByText('Ali · wan2.6-t2i')).toBeInTheDocument();
    expect(screen.getByText('Plan · wan2.7-image')).toBeInTheDocument();
    expect(screen.queryByText('Plan · wan2.6-t2i')).toBeNull();
    expect(screen.queryByText(/Disabled ·/)).toBeNull();
    expect(api.createRule).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Router · google/gemini-3-pro-image'));
    await waitFor(() => expect(onChange).toHaveBeenCalledWith('created'));
    expect(api.createRule).toHaveBeenCalledWith('', expect.objectContaining({
        scenario: 'imagegen',
        services: [expect.objectContaining({ provider: 'or', model: 'google/gemini-3-pro-image' })],
    }));
    expect(reload).toHaveBeenCalledOnce();
});

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { createDesignClient } from '@tingly-dev/tingly-design/client';
import { DesignCreateProjectDialog } from '@tingly-dev/tingly-design/react/create';

// TB leaves the folder name to tingly-design's own create dialog (no `projectName`), so a new project's folder
// follows its title the way standalone tingly-design names it. This pins that behaviour through the real dialog.
async function create(title: string, taken: string[]) {
    const api = {
        ...createDesignClient({ baseUrl: 'http://localhost/api/v1/design/' }),
        health: vi.fn().mockResolvedValue({ backendCapabilities: { projects: true, write: true, createProject: true } }),
        projects: vi.fn().mockResolvedValue(taken.map(name => ({ name, title: name, kind: 'slides' }))),
        createProject: vi.fn().mockResolvedValue({ name: 'created' }),
    };
    render(<DesignCreateProjectDialog client={api} initialKind="slides" language="en" onCancel={vi.fn()} onCreated={vi.fn()} />);
    await waitFor(() => expect(api.projects).toHaveBeenCalled());
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: title } });
    const name = screen.getByLabelText<HTMLInputElement>('Name');
    await waitFor(() => expect(name.value).not.toBe(''));
    fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(api.createProject).toHaveBeenCalledOnce());
    return { field: name.value, sent: api.createProject.mock.calls[0][0] };
}

it.each([
    { title: 'My Launch Deck', taken: [], expected: 'my-launch-deck' },
    { title: 'My Launch Deck', taken: ['my-launch-deck'], expected: 'my-launch-deck-2' },
    { title: 'My Launch Deck', taken: ['my-launch-deck', 'my-launch-deck-2'], expected: 'my-launch-deck-3' },
    { title: '发布会演示', taken: [], expected: 'slides' },
    { title: '发布会演示', taken: ['slides'], expected: 'slides-2' },
])('names "$title" with $taken taken as $expected', async ({ title, taken, expected }) => {
    const { field, sent } = await create(title, taken);
    expect(field).toBe(expected);
    expect(sent).toBe(expected);
});

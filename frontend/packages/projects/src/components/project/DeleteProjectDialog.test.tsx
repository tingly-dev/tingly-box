import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DeleteProjectDialog } from './DeleteProjectDialog';
import { ProjectCleanupView } from './ProjectCleanupDialog';

const m = vi.hoisted(() => ({ del: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key) }) }));
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { DELETE: m.del, GET: m.get } }));
vi.mock('../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
const project = { id: 'p', type: 'project', name: 'Payments', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
afterEach(() => { cleanup(); vi.clearAllMocks(); });

it('deletes only once the project name is typed back, and says nothing on disk goes', async () => {
    m.del.mockResolvedValue({ data: { ok: true }, response: new Response() });
    const onDeleted = vi.fn();
    render(<DeleteProjectDialog project={project as never} open onClose={vi.fn()} onDeleted={onDeleted} />);
    expect(screen.getByText('deletion.keeps')).toBeTruthy();
    const button = screen.getByRole('button', { name: 'deletion.confirm' });
    expect(button).toBeDisabled();
    const field = screen.getByRole('textbox', { name: 'deletion.typeName' });
    fireEvent.change(field, { target: { value: 'Payment' } });
    expect(button).toBeDisabled();
    fireEvent.change(field, { target: { value: ' Payments ' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { confirm_name: 'Payments' } }));
    await waitFor(() => expect(onDeleted).toHaveBeenCalled());
});

it('stays open and says why when the delete fails', async () => {
    m.del.mockResolvedValue({ error: { error: 'boom' }, response: new Response(null, { status: 500 }) });
    const onDeleted = vi.fn();
    render(<DeleteProjectDialog project={project as never} open onClose={vi.fn()} onDeleted={onDeleted} />);
    fireEvent.change(screen.getByRole('textbox', { name: 'deletion.typeName' }), { target: { value: 'Payments' } });
    fireEvent.click(screen.getByRole('button', { name: 'deletion.confirm' }));
    await waitFor(() => expect(m.notify).toHaveBeenCalledWith(expect.any(String), 'error'));
    expect(onDeleted).not.toHaveBeenCalled();
});

const report = {
    project_id: 'p', project_name: 'Payments', deleted: true, remaining: 3, bytes_total: 3 * 1024 ** 2, script: '#!/bin/sh\nset -e\n',
    items: [
        { kind: 'worktree', path: '/r/.claude/worktrees/a', repo: '/r', exists: true, bytes: 1024 ** 2, risky: true, warnings: [{ code: 'uncommitted' }], command: 'git -C /r worktree remove --force /r/.claude/worktrees/a' },
        { kind: 'branch', repo: '/r', branch: 'tp/b', exists: true, bytes: 0, warnings: [], note: { code: 'checked_out_elsewhere', detail: '/r' } },
        { kind: 'project_dir', path: '/data/p', exists: true, bytes: 2 * 1024 ** 2, warnings: [], command: 'chmod -R u+w /data/p && rm -rf /data/p' },
        { kind: 'transcript', path: '/c/x.jsonl', exists: false, bytes: 0, warnings: [] },
    ],
};

it('lists what is left with its command, flags work that would be lost, and offers no command where it has none', async () => {
    m.get.mockResolvedValue({ data: report, response: new Response() });
    render(<ProjectCleanupView projectId="p" />);
    expect(await screen.findByText('git -C /r worktree remove --force /r/.claude/worktrees/a')).toBeTruthy();
    expect(screen.getByText('chmod -R u+w /data/p && rm -rf /data/p')).toBeTruthy();
    expect(screen.getByText('deletion.note.uncommitted:{}')).toBeTruthy();
    expect(screen.getByText('deletion.risky')).toBeTruthy();
    expect(screen.getByText(/deletion\.noCommand · deletion\.note\.checked_out_elsewhere/)).toBeTruthy();
    expect(screen.getByText('deletion.copyAllHelp')).toBeTruthy();
    expect(screen.getByText(/deletion\.summary:\{"count":3/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /deletion\.removed:\{"count":1\}/ })).toBeTruthy();
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/cleanup', { params: { path: { id: 'p' } } });
});

it('copies the whole script', async () => {
    m.get.mockResolvedValue({ data: report, response: new Response() });
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(<ProjectCleanupView projectId="p" />);
    fireEvent.click(await screen.findByRole('button', { name: 'deletion.copyAll' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(report.script));
});

it('says when nothing is left', async () => {
    m.get.mockResolvedValue({ data: { ...report, remaining: 0, bytes_total: 0, items: [report.items[3]] }, response: new Response() });
    render(<ProjectCleanupView projectId="p" />);
    expect(await screen.findByText('deletion.nothingLeft')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'deletion.copyAll' })).toBeNull();
});

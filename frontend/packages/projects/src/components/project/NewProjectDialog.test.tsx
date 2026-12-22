import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { NewProjectDialog } from './NewProjectDialog';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key) }) }));
afterEach(cleanup);

const defaults = { thread_permission_mode: 'acceptEdits', thread_model: 'sonnet', max_running_threads: 6, auto_start_requests: true, github_auto: ['publish'] };

it('says what the project starts with, and links to the defaults', () => {
    const onEdit = vi.fn();
    render(<NewProjectDialog open onClose={vi.fn()} onCreate={vi.fn()} defaults={defaults as never} onEditDefaults={onEdit} />);
    const line = screen.getByTestId('defaults-line');
    expect(line).toHaveTextContent('acceptEdits');
    expect(line).toHaveTextContent('sonnet');
    expect(line).toHaveTextContent('projectDefaults.threadsAtOnce:{"count":6}');
    expect(line).toHaveTextContent('projectDefaults.autoStartOn');
    expect(line).toHaveTextContent('projectDefaults.githubOn:{"groups":"projectSettings.githubGroups.publish"}');
    fireEvent.click(screen.getByRole('button', { name: 'projectDefaults.edit' }));
    expect(onEdit).toHaveBeenCalled();
});

it('names the connection model when the defaults set none, and leaves out what is off', () => {
    render(<NewProjectDialog open onClose={vi.fn()} onCreate={vi.fn()} defaults={{ ...defaults, thread_model: '', auto_start_requests: false, github_auto: [] } as never} />);
    const line = screen.getByTestId('defaults-line');
    expect(line).toHaveTextContent('projectDefaults.connectionModel');
    expect(line).not.toHaveTextContent('projectDefaults.autoStartOn');
    expect(line).not.toHaveTextContent('GitHub');
});

it('shows no line before the defaults are read', () => {
    render(<NewProjectDialog open onClose={vi.fn()} onCreate={vi.fn()} defaults={null} />);
    expect(screen.queryByTestId('defaults-line')).not.toBeInTheDocument();
});

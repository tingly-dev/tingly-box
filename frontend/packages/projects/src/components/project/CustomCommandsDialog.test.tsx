import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CustomCommandsDialog } from './CustomCommandsDialog';
import type { CustomCommandInfo } from '../../client';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(cleanup);

const projectCommand: CustomCommandInfo = { name: 'review', description: 'Review the diff', prompt: 'Review: $ARGUMENTS', arguments: true, source: 'skill' };

describe('CustomCommandsDialog', () => {
    it('lists the project commands and saves an added one', async () => {
        const save = vi.fn().mockResolvedValue(undefined);
        const onClose = vi.fn();
        render(<CustomCommandsDialog open onClose={onClose} commands={[projectCommand]} onSave={save} />);

        expect(screen.getByText('/review')).toBeVisible();

        fireEvent.click(screen.getByRole('button', { name: 'project.commands.add' }));
        fireEvent.change(screen.getByLabelText('project.commands.name'), { target: { value: 'Deploy' } });
        fireEvent.change(screen.getByLabelText('project.commands.description'), { target: { value: 'Ship it' } });
        fireEvent.change(screen.getByLabelText('project.commands.prompt'), { target: { value: 'Do $ARGUMENTS' } });
        fireEvent.click(screen.getByRole('button', { name: 'project.commands.add' }));

        expect(screen.getByText('/deploy')).toBeVisible();
        fireEvent.click(screen.getByRole('button', { name: 'common.save' }));

        await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
        expect(save).toHaveBeenCalledWith([
            { name: 'deploy', description: 'Ship it', prompt: 'Do $ARGUMENTS', arguments: true },
            { name: 'review', description: 'Review the diff', prompt: 'Review: $ARGUMENTS', arguments: true },
        ]);
        expect(onClose).toHaveBeenCalled();
    });

    it('refuses a malformed name before saving', () => {
        const save = vi.fn();
        render(<CustomCommandsDialog open onClose={vi.fn()} commands={[]} onSave={save} />);

        fireEvent.click(screen.getByRole('button', { name: 'project.commands.add' }));
        fireEvent.change(screen.getByLabelText('project.commands.name'), { target: { value: 'Bad Name' } });
        fireEvent.change(screen.getByLabelText('project.commands.description'), { target: { value: 'd' } });
        fireEvent.change(screen.getByLabelText('project.commands.prompt'), { target: { value: 'p' } });
        fireEvent.click(screen.getByRole('button', { name: 'project.commands.add' }));

        expect(screen.getByText('project.commands.badName')).toBeVisible();
        expect(save).not.toHaveBeenCalled();
    });

    it('lists only the canonical skills, not the read-only Claude/global sources', () => {
        const readOnly: CustomCommandInfo = { name: 'legacy', description: 'Old', prompt: 'old', arguments: false, source: 'claude-command' };
        render(<CustomCommandsDialog open onClose={vi.fn()} commands={[projectCommand, readOnly]} onSave={vi.fn()} />);
        expect(screen.getByText('/review')).toBeVisible();
        expect(screen.queryByText('/legacy')).not.toBeInTheDocument();
    });
});

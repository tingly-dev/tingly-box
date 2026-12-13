import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { NotificationProvider as Standalone, useNotify } from '../../packages/projects/src/hooks/useNotify';
import { NotificationProvider } from './NotificationContext';
import { getNotifyItems, notify } from '@/utils/notify';

afterEach(() => {
    cleanup();
    notify.clear();
    vi.useRealTimers();
});

it('keeps activation and close separate and multiple destinations independently accessible', () => {
    const onClick = vi.fn();
    const navigation = { onClick, closeLabel: '关闭', label: '打开' };
    notify.info('Question', { title: 'One', navigation });
    notify.info('Report', { title: 'Two', navigation });
    render(<NotificationProvider><div /></NotificationProvider>);
    fireEvent.click(screen.getAllByRole('button', { name: '关闭' })[0]);
    expect(onClick).not.toHaveBeenCalled();
    const target = screen.getByRole('button', { name: /Two.*Report/ });
    expect(target.tagName).toBe('BUTTON');
    fireEvent.click(target);
    expect(onClick).toHaveBeenCalledTimes(1);
});

it('refreshes a keyed toast during exit without losing the replacement or ordinary error actions', () => {
    vi.useFakeTimers();
    notify.error('Oops', { duration: 1 });
    notify.info('First', { key: 'a', duration: 100 });
    render(<NotificationProvider><div /></NotificationProvider>);
    act(() => vi.advanceTimersByTime(120));
    act(() => { notify.info('Second', { key: 'a', duration: 1000 }); });
    act(() => vi.advanceTimersByTime(300));
    expect(screen.getByText('Second')).toBeVisible();
    expect(screen.getByRole('button', { name: 'copy error' })).toBeVisible();
    act(() => vi.advanceTimersByTime(1000));
    act(() => vi.advanceTimersByTime(500));
    expect(getNotifyItems().map(i => i.message)).toEqual(['Oops']);
});

it('routes standalone useNotify calls through the same stack as navigation prompts', () => {
    function Trigger() {
        const show = useNotify();
        return <button onClick={() => show('Saved', 'success')}>Save</button>;
    }
    render(<Standalone><Trigger /></Standalone>);
    fireEvent.click(screen.getByText('Save'));
    expect(getNotifyItems()).toMatchObject([{ message: 'Saved', severity: 'success' }]);
    expect(screen.getAllByText('Saved')).toHaveLength(1);
});

it('bounds a burst without evicting an unrelated persistent error', () => {
    notify.error('Keep me');
    const navigation = { onClick: vi.fn(), closeLabel: 'Close', label: 'Open' };
    for (let i = 1; i <= 7; i++) notify.info(`Thread ${i}`, { navigation });
    expect(getNotifyItems().map(item => item.message)).toEqual(['Keep me', 'Thread 4', 'Thread 5', 'Thread 6', 'Thread 7']);
});

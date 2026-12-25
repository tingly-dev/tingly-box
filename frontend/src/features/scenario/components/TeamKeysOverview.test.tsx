import { act, fireEvent, render, renderHook, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { SharingKey } from '@/features/team/SharingKeysTable';
import type { Team } from '@/types/team';
import { keyRef } from '@/utils/sharingKey';
import TeamKeysOverview, { useTeamKeysOverviewExpanded } from './TeamKeysOverview';

// t() echoes the key, plus the count so the folded line's number is checkable.
vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        t: (key: string, opts?: { count?: number }) => (opts?.count !== undefined ? `${key}:${opts.count}` : key),
    }),
}));

const team: Team = {
    id: 'team-1', name: 'Default', slug: 'default', enabled: true, is_default: true,
    created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z',
};

const makeKey = (i: number, enabled = true): SharingKey => ({
    key_id: String(i),
    hint: `tb-share-…${String(i).padStart(4, '0')}`,
    user_id: `user-${i}`,
    team_id: 'team-1',
    display_name: `Person ${i}`,
    enabled,
    created_at: '2026-10-01T00:00:00Z',
});

const makeActions = () => ({
    visibleTokens: {} as Record<string, string>,
    onToggleVisibility: vi.fn(),
    onCopy: vi.fn(),
    onToggleEnabled: vi.fn(),
    onDelete: vi.fn(),
    onMove: vi.fn(),
});

const renderOverview = (keys: SharingKey[], expanded: boolean, extra: Partial<React.ComponentProps<typeof TeamKeysOverview>> = {}) =>
    render(
        <TeamKeysOverview
            team={team}
            keys={keys}
            loading={false}
            expanded={expanded}
            onToggle={vi.fn()}
            actions={makeActions()}
            onCreate={vi.fn()}
            {...extra}
        />,
    );

describe('TeamKeysOverview', () => {
    it('open: each key has the same Limits control as the all-keys table, blue when that person has a limit', () => {
        const onLimits = vi.fn();
        const actions = { ...makeActions(), onLimits, limitedUserIds: new Set(['user-2']) };
        renderOverview([makeKey(1), makeKey(2)], true, { actions });
        const rows = screen.getAllByRole('listitem');
        const buttons = rows.map((row) => within(row).getByRole('button', { name: 'sharingKeys.table.limitsTooltip' }));
        expect(buttons[0].className).not.toContain('colorPrimary');
        expect(buttons[1].className).toContain('colorPrimary');
        fireEvent.click(buttons[1]);
        expect(onLimits).toHaveBeenCalledWith(expect.objectContaining({ user_id: 'user-2' }));
    });

    it('open: no Limits control when the surface does not offer limits', () => {
        renderOverview([makeKey(1)], true);
        expect(screen.queryByRole('button', { name: 'sharingKeys.table.limitsTooltip' })).toBeNull();
    });

    it('folded: one line with the key count, no keys or actions', () => {
        const onToggle = vi.fn();
        renderOverview([makeKey(1), makeKey(2), makeKey(3, false), makeKey(4), makeKey(5)], false, { onToggle });
        expect(screen.getByTestId('team-keys-count')).toHaveTextContent('sharingKeys.overview.count:5');
        expect(screen.queryByText('Person 1')).toBeNull();
        expect(screen.queryByText('sharingKeys.createToken')).toBeNull();
        fireEvent.click(screen.getByRole('button', { expanded: false }));
        expect(onToggle).toHaveBeenCalledOnce();
    });

    it('open: lists every key by person, masked', () => {
        const keys = Array.from({ length: 12 }, (_, i) => makeKey(i + 1));
        renderOverview(keys, true);
        const list = screen.getByRole('list', { name: 'sharingKeys.title' });
        const rows = within(list).getAllByRole('listitem');
        expect(rows).toHaveLength(12);
        keys.forEach((key) => expect(within(list).getByText(key.display_name)).toBeInTheDocument());
        // the server's hint until revealed: lists never carry the key (.design/team.md §14)
        expect(within(rows[0]).getByText(keys[0].hint)).toBeInTheDocument();
    });

    it('open: the chevron folds it, Create creates', () => {
        const onToggle = vi.fn();
        const onCreate = vi.fn();
        renderOverview([makeKey(1)], true, { onToggle, onCreate });
        fireEvent.click(screen.getByRole('button', { name: 'sharingKeys.createToken' }));
        expect(onCreate).toHaveBeenCalledOnce();
        expect(onToggle).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { expanded: true }));
        expect(onToggle).toHaveBeenCalledOnce();
    });

    it('wires each row to the key actions', () => {
        const key = makeKey(1);
        const actions = makeActions();
        renderOverview([key], true, { actions });
        const row = screen.getByRole('listitem');
        fireEvent.click(within(row).getByLabelText('Person 1 sharingKeys.table.status'));
        expect(actions.onToggleEnabled).toHaveBeenCalledWith(key);
        fireEvent.click(within(row).getByRole('button', { name: 'sharingKeys.table.moveTooltip' }));
        expect(actions.onMove).toHaveBeenCalledWith(key);
        fireEvent.click(within(row).getByRole('button', { name: 'sharingKeys.table.deleteTooltip' }));
        expect(actions.onDelete).toHaveBeenCalledWith(key);
    });

    it('reveals a key the user asked to see', () => {
        const key = makeKey(1);
        renderOverview([key], true, { actions: { ...makeActions(), visibleTokens: { [keyRef(key)]: 'tb-share-revealed-0001' } } });
        expect(screen.getByText('tb-share-revealed-0001')).toBeInTheDocument();
    });

    it('shows a quiet empty state for a Team without keys', () => {
        renderOverview([], true);
        expect(screen.getByTestId('team-keys-count')).toHaveTextContent('sharingKeys.overview.count:0');
        expect(screen.getByText('sharingKeys.overview.empty')).toBeInTheDocument();
        expect(screen.queryByRole('list')).toBeNull();
    });
});

describe('useTeamKeysOverviewExpanded', () => {
    beforeEach(() => localStorage.clear());

    it('starts folded and remembers the user\'s choice across reloads', () => {
        const { result } = renderHook(() => useTeamKeysOverviewExpanded());
        expect(result.current.expanded).toBe(false);
        act(() => result.current.toggle());
        expect(result.current.expanded).toBe(true);
        expect(localStorage.getItem('team-keys-overview-expanded')).toBe('true');
        // a fresh mount (page reload) starts from the saved choice
        const again = renderHook(() => useTeamKeysOverviewExpanded());
        expect(again.result.current.expanded).toBe(true);
        act(() => again.result.current.toggle());
        expect(renderHook(() => useTeamKeysOverviewExpanded()).result.current.expanded).toBe(false);
    });

    it('stays folded without storage', () => {
        const spy = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
        const { result } = renderHook(() => useTeamKeysOverviewExpanded());
        expect(result.current.expanded).toBe(false);
        spy.mockRestore();
    });
});

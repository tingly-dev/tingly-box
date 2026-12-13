import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useActivityItems } from './useActivityItems';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? _key }),
}));
vi.mock('../contexts/FeatureFlagsContext', () => ({
    useFeatureFlags: () => ({ skillIde: false, enableGuardrails: false, enableBench: false, enableProjects: true }),
}));
vi.mock('./useProjectsWaiting', () => ({ useProjectsWaiting: () => false }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ profiles: {} }) }));
vi.mock('@/features/mcp/profileStore', () => ({ useMCPProfiles: () => [] }));
vi.mock('@/features/image/imageProfileStore', () => ({ useImageProfiles: () => ['old', 'newer'].map((id, index) => ({ id, name: id, updatedAt: 10 - index, refs: [] })) }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ teams: [] }) }));

describe('Workspace rail item', () => {
    const workspace = () => renderHook(() => useActivityItems()).result.current.find((i) => i.key === 'projects')!;

    it('opens the Workspace home, not the Projects list', () => {
        expect(workspace().defaultPath).toBe('/workspace');
    });

    it('stays lit on the home and on every page under it', () => {
        const child = workspace().children!.find((c) => c.type !== 'divider')!;
        const match = (child as { match: (p: string) => boolean }).match;
        for (const path of ['/workspace', '/projects', '/projects/p1', '/projects/folder', '/projects/im', '/bots/overview']) {
            expect(match(path), path).toBe(true);
        }
    });
});

it('lists drawings in reverse insertion order regardless of edits and keeps both assistant routes under one entry', () => {
    const image = renderHook(() => useActivityItems()).result.current.find((i) => i.key === 'image')!;
    const rows = image.children!.filter(item => item.type !== 'divider');
    expect(rows.map(row => row.path)).toEqual([
        '/image/playground', '/image/profile/newer', '/image/profile/old',
        '/image/idea-to-prompt', '/image/library',
    ]);
    expect(image.defaultPath).toBe('/image/playground');
    expect(image.children![3].type).toBe('divider');
    expect(rows[0].sectionActionFor).toBe('imageProfile.recent');
    expect(rows[3].match?.('/image/to-prompt')).toBe(true);
});


it('omits the Power-ups group when its features are all disabled', () => {
    const items = renderHook(() => useActivityItems()).result.current;
    const children = items.find(item => item.key === 'scenario')!.children!;
    expect(children.some(row => row.type !== 'divider' && row.group === 'Power-ups')).toBe(false);
    expect(children.at(-1)?.type).not.toBe('divider');
});

it('keeps desktop Team Keys and Add Team without inventing a default team when empty', () => {
    const gateway = renderHook(() => useActivityItems()).result.current.find(item => item.key === 'scenario')!;
    const rows = gateway.children!.filter(row => row.type !== 'divider').filter(row => row.group === 'Team');
    expect(rows.map(row => row.path)).toEqual(['/agent/team/keys', '#add-team']);
    expect(rows.every(row => !row.hideId && !row.hidden)).toBe(true);
});

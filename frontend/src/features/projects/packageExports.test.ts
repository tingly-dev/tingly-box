import { expect, it } from 'vitest';
import * as host from '@tingly/projects';
import oldHome from '@tingly/projects/pages/WorkspaceHomePage';
import home from '@tingly/projects/pages/ProjectsHomePage';
import * as oldHints from '@tingly/projects/workspace-im-hint';
import * as hints from '@tingly/projects/im-hint';

it('keeps host entry points compatible', () => {
    expect(home).toBeTypeOf('function');
    expect(oldHome).toBe(home);
    expect(host.WorkspaceHomePage).toBe(home);
    expect(host.ProjectsHomePage).toBe(home);
    expect(host.WorkspaceLayout).toBe(host.PaneLayout);
    expect(host.useWorkspacePane).toBe(host.useSidePane);
    expect(oldHints.armWorkspaceImHint).toBe(hints.armProjectsImHint);
    expect(oldHints.disarmWorkspaceImHint).toBe(hints.disarmProjectsImHint);
    expect(oldHints.dismissWorkspaceImHint).toBe(hints.dismissProjectsImHint);
});

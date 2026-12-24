// Route contract: every path another surface hands to the router must land
// on a real page, not fall through to the `*` catch-all (which silently
// redirects to /agent). Surfaces checked here:
//   - the Wails tray and app menus (gui/wails3/routes.go), which navigate by
//     string and have no compiler to tell them a route moved;
//   - the tray hub panel's jumps into the main window (shellRoutes.ts);
//   - every <Navigate to=...> inside the route table itself, so a legacy
//     redirect can't point at a path that no longer exists.
import { isValidElement, type ReactNode } from 'react';
import { createRoutesFromElements, matchRoutes, Navigate, type RouteObject } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { appRoutes } from './appRoutes';
import { SHELL_ROUTES } from './shellRoutes';
import ExperimentalFeatureGate from '@/components/ExperimentalFeatureGate';
// Read through Vite (?raw) rather than node:fs so the suite needs no
// @types/node, same as i18n/locales/tKeyCoverage.test.ts.
import appMenuGo from '../../../gui/wails3/appmenu.go?raw';
import routesGo from '../../../gui/wails3/routes.go?raw';
import runGo from '../../../gui/wails3/run.go?raw';
import systrayGo from '../../../gui/wails3/systray.go?raw';
import windowGo from '../../../gui/wails3/window.go?raw';

const routes = createRoutesFromElements(appRoutes);

function resolvesToPage(path: string): boolean {
    const pathname = path.split(/[?#]/)[0];
    const matches = matchRoutes(routes, pathname);
    if (!matches || matches.length === 0) return false;
    return matches[matches.length - 1].route.path !== '*';
}

// Collect the `to` of every <Navigate> reachable from a route element,
// including ones wrapped in gates like <ExperimentalFeatureGate>.
function navigateTargets(node: ReactNode, out: string[] = []): string[] {
    if (Array.isArray(node)) {
        node.forEach((n) => navigateTargets(n, out));
    } else if (isValidElement<{ to?: unknown; children?: ReactNode }>(node)) {
        if (node.type === Navigate && typeof node.props.to === 'string') out.push(node.props.to);
        navigateTargets(node.props.children, out);
    }
    return out;
}

function allNavigateTargets(rs: RouteObject[]): string[] {
    return rs.flatMap((r) => [...navigateTargets(r.element), ...allNavigateTargets(r.children ?? [])]);
}

describe('route contract', () => {
    it('lets the frontend restore the page when opening the default desktop window', () => {
        expect(routesGo.match(/RouteHome\s*=\s*"([^"]+)"/)?.[1]).toBe('/');
        expect(windowGo).toMatch(/if target == ""\s*\{\s*target = RouteHome\b/);
    });

    it('opens Logs directly under Dashboard from native menus and the tray hub, with no System alias', () => {
        expect(SHELL_ROUTES.logs).toBe('/dashboard/logs');
        expect(routesGo.match(/RouteLogs\s*=\s*"([^"]+)"/)?.[1]).toBe(SHELL_ROUTES.logs);
        expect(matchRoutes(routes, SHELL_ROUTES.logs)!.at(-1)!.route.path).toBe(SHELL_ROUTES.logs);
        expect(resolvesToPage('/system/logs')).toBe(false);
    });

    it('resolves the paths the Wails tray navigates to', () => {
        const paths = [...routesGo.matchAll(/^\s*Route\w+\s*=\s*"([^"]+)"/gm)].map((m) => m[1]);
        expect(paths.length).toBeGreaterThan(0);
        expect(paths.filter((p) => !resolvesToPage(p))).toEqual([]);
    });

    it('keeps tray navigation on the shared route constants', () => {
        // A raw "/..." literal passed to the main-window navigation helpers
        // would bypass routes.go and therefore this contract.
        for (const src of [systrayGo, runGo, windowGo, appMenuGo]) {
            expect(src).not.toMatch(/showMainWindow\([^)]*"\//);
            expect(src).not.toMatch(/openMain\("\//);
        }
    });

    it('resolves the paths the tray hub panel jumps to', () => {
        const paths = Object.values(SHELL_ROUTES);
        expect(paths.filter((p) => !resolvesToPage(p))).toEqual([]);
    });

    it('points every redirect at a real page', () => {
        const targets = allNavigateTargets(routes);
        expect(targets.length).toBeGreaterThan(0);
        expect(targets.filter((t) => !resolvesToPage(t))).toEqual([]);
    });

    it('has a Workspace home next to the Projects and Workdir pages', () => {
        expect(['/workspace', '/projects', '/projects/folder', '/projects/some-id'].filter((p) => !resolvesToPage(p))).toEqual([]);
        const home = matchRoutes(routes, '/workspace')!.at(-1)!.route;
        const list = matchRoutes(routes, '/projects')!.at(-1)!.route;
        expect(home).not.toBe(list);
    });

    it('mounts Team links directly under the same layout as other gateway pages', () => {
        const parent = (path: string) => matchRoutes(routes, path)!.at(-2)!.route;
        for (const path of ['/agent/team', '/agent/team/keys', '/agent/team/t1']) {
            expect(resolvesToPage(path)).toBe(true);
            expect(parent(path)).toBe(parent('/agent/codex'));
        }
    });

    it('serves Bench and drawing routes without a feature gate', () => {
        for (const path of ['/bench', '/image/playground', '/image/library', '/image/api']) {
            const element = matchRoutes(routes, path)!.at(-1)!.route.element;
            expect(resolvesToPage(path)).toBe(true);
            expect(isValidElement(element) && element.type).not.toBe(ExperimentalFeatureGate);
        }
    });

    it('keeps legacy Image and Team links pointed at the right gateway pages', () => {
        const target = (path: string) => navigateTargets(matchRoutes(routes, path)!.at(-1)!.route.element);
        expect(target('/agent/image')).toEqual(['/image/api']);
        expect(target('/agent/imagegen')).toEqual(['/image/api']);
        expect(target('/agent/playground')).toEqual(['/image/playground']);
        expect(target('/tingly-box-token')).toEqual(['/agent/team/keys']);
    });

    it('sends legacy MCP links to the tools or profiles page', () => {
        expect(
            ['/mcp', '/mcp/routes', '/mcp/tools', '/mcp/profiles', '/mcp/profile/default', '/mcp/profile/new', '/mcp/server-tools', '/mcp/sources', '/mcp/clients'].filter(
                (path) => !resolvesToPage(path)
            )
        ).toEqual([]);
        const target = (path: string) => navigateTargets(matchRoutes(routes, path)!.at(-1)!.route.element);
        expect(target('/tools/servertool')).toEqual(['/mcp/tools']);
        expect(target('/mcp/server-tools')).toEqual(['/mcp/tools']);
        expect(target('/mcp/clients')).toEqual(['/mcp/profile/default']);
        expect(target('/mcp')).toEqual(['/mcp/profile/default']);
    });

    it('falls through to the catch-all for unknown paths', () => {
        // Guards the helper itself: if this ever passes, resolvesToPage is
        // not actually detecting the catch-all.
        expect(resolvesToPage('/agent/claude-code')).toBe(false);
        expect(resolvesToPage('/agent/claude_code')).toBe(true);
    });

    it('keeps retired recording bookmarks reachable while preserving the Skills gate', () => {
        expect(resolvesToPage('/prompt/user')).toBe(true);
        const retired = matchRoutes(routes, '/prompt/user')!.at(-1)!.route.element;
        expect(isValidElement(retired) && retired.type).not.toBe(ExperimentalFeatureGate);
        const skills = matchRoutes(routes, '/prompt/skill')!.at(-1)!.route.element;
        expect(isValidElement<{ feature: string }>(skills) && skills.type).toBe(ExperimentalFeatureGate);
        expect(isValidElement<{ feature: string }>(skills) && skills.props.feature).toBe('skill_ide');
    });
});

it('reserves separate creation and trash views without shadowing project names', () => {
    for (const path of ['/design', '/design/new/blank', '/design/trash/list', '/design/trash', '/design/new']) expect(resolvesToPage(path)).toBe(true);
});

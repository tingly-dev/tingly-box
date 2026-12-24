import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import ProtectedRoute from '@/components/ProtectedRoute';
import { loginDestination } from './returnLocation';

vi.mock('@/contexts/AuthContext', () => ({
    useAuth: () => ({ isAuthenticated: false, isLoading: false }),
}));

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    sessionStorage.clear();
});

function LoginProbe() {
    return <div>{loginDestination(useLocation())}</div>;
}

it.each(['/projects/p1?thread=t1', '/projects/folder?path=%2Frepo&session=s#anchor'])(
    'keeps %s across sign-in and login page reloads', path => {
        render(
            <MemoryRouter initialEntries={[path]}>
                <Routes>
                    <Route path="/projects/:id" element={<ProtectedRoute><div /></ProtectedRoute>} />
                    <Route path="/login" element={<LoginProbe />} />
                </Routes>
            </MemoryRouter>,
        );
        expect(screen.getByText(path)).toBeVisible();
        expect(loginDestination({ search: '' })).toBe(path);
    });

it('honors explicit desktop targets ahead of stale session state', () => {
    sessionStorage.setItem('redirectAfterLogin', '/system');
    expect(loginDestination({ search: '?next=/hub' })).toBe('/hub');
    expect(loginDestination({ search: '?next=/' })).toBe('/');
});

it.each(['//example.org', 'https://example.org', '/login/token', '/a/..//example.org'])(
    'ignores invalid return target %s', target => {
        expect(loginDestination({ search: '?next=' + encodeURIComponent(target) })).toBe('/');
    });

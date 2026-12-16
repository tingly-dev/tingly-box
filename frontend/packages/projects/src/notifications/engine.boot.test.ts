import { beforeEach, describe, expect, it, vi } from 'vitest';

// Importing a preloaded chunk must not open an unauthenticated connection.
// Only the application bridge, after host setup, starts watching.
const subscribers = new Set<(ev: unknown) => void>();
vi.mock('../hooks/projectListStore', () => ({
    subscribeProjectList: (_client: unknown, _onChange: unknown, onEvent: (ev: unknown) => void) => {
        subscribers.add(onEvent);
        return () => {
            subscribers.delete(onEvent);
        };
    },
    getProjectList: () => [],
}));

class FakeNotification {
    static permission: NotificationPermission = 'granted';
    static instances: FakeNotification[] = [];
    onclick: (() => void) | null = null;
    constructor(public title: string, public options?: NotificationOptions) {
        FakeNotification.instances.push(this);
    }
    close() {}
}

beforeEach(() => {
    vi.resetModules();
    subscribers.clear();
    FakeNotification.permission = 'granted';
    FakeNotification.instances.length = 0;
    vi.stubGlobal('Notification', FakeNotification);
    window.localStorage.removeItem('tingly-project.notifications');
    Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true });
    document.hasFocus = () => false;
});

const mount = async () => {
    const engine = await import('./engine');
    expect(subscribers.size).toBe(0);
    engine.setNotificationUi({
        t: key => key, navigate: vi.fn(), paths: { project: id => `/p/${id}`, folder: () => '/f' },
        toast: { show: vi.fn(), dismiss: vi.fn() },
    });
    return engine;
};

describe('the engine at page load', () => {
    it('is already watching when the permission is granted and the user has not turned it off', async () => {
        const engine = await mount();
        expect(subscribers.size).toBe(1);
        const emit = (ev: unknown) => subscribers.forEach((s) => s(ev));
        emit({ type: 'thread', project_id: 'p1', data: { id: 't1', project_id: 'p1', status: 'working', title: 'T' } });
        emit({ type: 'thread', project_id: 'p1', data: { id: 't1', project_id: 'p1', status: 'waiting', title: 'T', wait_reason: 'Approve?' } });
        expect(FakeNotification.instances).toHaveLength(1);
        engine.detachNotificationUi();
    });

    it('stays off when the user turned it off', async () => {
        window.localStorage.setItem('tingly-project.notifications', '0');
        await mount();
        expect(subscribers.size).toBe(0);
    });

    it('watches once without permission and leaves on unmount', async () => {
        FakeNotification.permission = 'default';
        const engine = await mount();
        engine.syncNotifications();
        expect(subscribers.size).toBe(1);
        engine.detachNotificationUi();
        expect(subscribers.size).toBe(0);
    });
});

import { localStore, sessionStore } from '@/utils/browserStorage';

const activityKey = 'layout.activeActivity';
const sectionKey = 'layout.railSection';

// A menu click selects a tab-local activity immediately. Only the resolved
// activity becomes the fallback for new tabs. The URL always takes priority.
export const menuMemory = {
    activity: () => sessionStore.get(activityKey) || localStore.get(activityKey) || null,
    selectActivity: (key: string) => sessionStore.set(activityKey, key),
    saveActivity(key: string) {
        sessionStore.set(activityKey, key);
        localStore.set(activityKey, key);
    },
    section: () => sessionStore.get(sectionKey) ?? null,
    selectSection: (key: string) => sessionStore.set(sectionKey, key),
};

// Synchronous access for both startup code and hooks. Accessing the storage
// property itself can throw in a restricted browser context.
function browserStorage(area: 'localStorage' | 'sessionStorage') {
    return {
        // null means missing, undefined means the store is unavailable.
        get(key: string): string | null | undefined {
            try {
                return window[area].getItem(key);
            } catch {
                return undefined;
            }
        },
        set(key: string, value: string | null): boolean {
            try {
                if (value === null) window[area].removeItem(key);
                else window[area].setItem(key, value);
                return true;
            } catch {
                return false;
            }
        },
    };
}

export const localStore = browserStorage('localStorage');
export const sessionStore = browserStorage('sessionStorage');

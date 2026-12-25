import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/services/api';
import type { Provider } from '@/types/provider';

type Notify = (message: string, severity: 'success' | 'error') => void;

/** The token fields POST /oauth/refresh answers with. */
interface RefreshedTokens {
    access_token?: string;
    refresh_token?: string;
    expires_at?: string;
}

/**
 * The Credentials page's provider list and the writes that change one row.
 *
 * Only the first read shows the page's loading state. After that, an action
 * changes its own row and leaves the rest of the page mounted — scroll
 * position, open menus and view state stay where they were:
 * - toggle and delete change the row at once and put it back if the server
 *   refuses (a second toggle on a row with one in flight is ignored);
 * - edit, token refresh and reauthorize apply what the server answered for
 *   that one row;
 * - add re-reads the list quietly, since the add flows (form, import, OAuth,
 *   cloud) can create one row or several.
 */
export function useCredentialList(notify: Notify) {
    const { t } = useTranslation();
    const [providers, setProviders] = useState<Provider[]>([]);
    const [loading, setLoading] = useState(true);
    const providersRef = useRef(providers);
    useEffect(() => { providersRef.current = providers; });
    const toggling = useRef(new Set<string>());

    const applyList = useCallback((result: Awaited<ReturnType<typeof api.getProviders>>) => {
        if (result?.success) setProviders(result.data);
        else notify(t('credentialPage.loadFailed', { error: result?.error }), 'error');
    }, [notify, t]);

    // The first read is the only one that shows the loading state.
    const applyFirst = useEffectEvent((result: Awaited<ReturnType<typeof api.getProviders>>) => {
        applyList(result);
        setLoading(false);
    });
    useEffect(() => {
        let active = true;
        void api.getProviders().then((result) => { if (active) applyFirst(result); });
        return () => { active = false; };
    }, []);

    /** Re-read the whole list without the page's loading state. */
    const reload = useCallback(async () => { applyList(await api.getProviders()); }, [applyList]);

    const patch = useCallback((uuid: string, update: (p: Provider) => Provider) => {
        setProviders((list) => list.map((p) => (p.uuid === uuid ? update(p) : p)));
    }, []);

    /** Put the server's copy of one provider in place of its row. */
    const replace = useCallback((uuid: string, next: Provider | undefined) => {
        if (!next || next.uuid !== uuid) return false;
        patch(uuid, (p) => ({ ...p, ...next }));
        return true;
    }, [patch]);

    /** Re-read one provider (when an answer carries no row). */
    const reloadOne = useCallback(async (uuid: string) => {
        const result = await api.getProvider(uuid);
        if (!result?.success || !replace(uuid, result.data)) await reload();
    }, [reload, replace]);

    const toggle = useCallback(async (uuid: string) => {
        const provider = providersRef.current.find((p) => p.uuid === uuid);
        if (!provider || toggling.current.has(uuid)) return;
        const previous = provider.enabled;
        toggling.current.add(uuid);
        patch(uuid, (p) => ({ ...p, enabled: !previous }));
        try {
            const result = await api.toggleProvider(uuid);
            if (!result?.success) throw new Error(result?.error || t('credentialPage.unknownError'));
            const enabled = result.data?.enabled;
            if (typeof enabled === 'boolean') patch(uuid, (p) => ({ ...p, enabled }));
            if (result.message) notify(result.message, 'success');
        } catch (error) {
            patch(uuid, (p) => ({ ...p, enabled: previous }));
            notify(t('credentialPage.toggleFailed', { error: error instanceof Error ? error.message : String(error) }), 'error');
        } finally {
            toggling.current.delete(uuid);
        }
    }, [notify, patch, t]);

    const remove = useCallback(async (uuid: string) => {
        const list = providersRef.current;
        const index = list.findIndex((p) => p.uuid === uuid);
        if (index < 0) return;
        const removed = list[index];
        setProviders((current) => current.filter((p) => p.uuid !== uuid));
        let error: string | undefined;
        try {
            const result = await api.deleteProvider(uuid);
            if (!result?.success) error = result?.error || t('credentialPage.unknownError');
        } catch (e) {
            error = e instanceof Error ? e.message : String(e);
        }
        if (error === undefined) {
            notify(t('credentialPage.deleted'), 'success');
            return;
        }
        // Back where it was (other rows may have changed meanwhile).
        setProviders((current) => {
            if (current.some((p) => p.uuid === uuid)) return current;
            const next = [...current];
            next.splice(Math.min(index, next.length), 0, removed);
            return next;
        });
        notify(t('credentialPage.deleteFailed', { error }), 'error');
    }, [notify, t]);

    /** Apply the tokens a refresh answered with to the row's OAuth detail. */
    const applyRefreshedTokens = useCallback(async (uuid: string, tokens: RefreshedTokens | undefined) => {
        if (!tokens?.access_token) { await reloadOne(uuid); return; }
        patch(uuid, (p) => ({
            ...p,
            oauth_detail: {
                ...p.oauth_detail,
                access_token: tokens.access_token,
                ...(tokens.refresh_token ? { refresh_token: tokens.refresh_token } : {}),
                ...(tokens.expires_at ? { expires_at: tokens.expires_at } : {}),
            } as Provider['oauth_detail'],
        }));
    }, [patch, reloadOne]);

    return { providers, setProviders, loading, reload, reloadOne, replace, toggle, remove, applyRefreshedTokens };
}

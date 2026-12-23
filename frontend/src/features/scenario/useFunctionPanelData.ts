import { useState, useEffect, useCallback } from 'react';
import { api } from '../../services/api';
import type { Provider } from '../../types/provider';
import { notify } from '@/utils/notify';
import { writeToClipboard } from '@tingly/ui/utils/clipboard';
import { useScopeApi } from '@/features/scenario/scopeApi';

export const useFunctionPanelData = () => {
    const scope = useScopeApi();
    const [showTokenModal, setShowTokenModal] = useState(false);
    const [generatedToken, setGeneratedToken] = useState<string>('');
    const [apiKey, setApiKey] = useState<string>('');
    const [providers, setProviders] = useState<Provider[]>([]);
    const [loading, setLoading] = useState(true);

    const showNotification = useCallback((
        message: string,
        severity: 'success' | 'info' | 'warning' | 'error' = 'info',
        autoHideDuration: number = 6000
    ) => {
        notify.show(severity, message, { duration: autoHideDuration });
    }, []);

    const copyToClipboard = useCallback(async (text: string, label: string) => {
        try {
            await writeToClipboard(text);
            showNotification(`${label} copied to clipboard!`, 'success');
        } catch (err) {
            showNotification('Failed to copy to clipboard', 'error');
        }
    }, [showNotification]);

    // The instance's own model token; a Team page never shows it (members use Team Keys).
    const loadToken = useCallback(async () => {
        if (!scope.instanceWide) return;
        const result = await api.getToken();
        if (result.token) {
            setApiKey(result.token);
        }
    }, [scope]);

    const loadProviders = useCallback(async () => {
        const result = await scope.getProviders();
        if (result.success) {
            setProviders(result.data);
        }
        setLoading(false);
    }, [scope]);

    const loadData = useCallback(async () => {
        await Promise.all([loadToken(), loadProviders()]);
    }, [loadToken, loadProviders]);

    const generateToken = useCallback(async (clientId: string = 'web') => {
        const result = await api.generateToken(clientId);
        if (result.success) {
            setGeneratedToken(result.data.token);
            copyToClipboard(result.data.token, 'Token');
            return result.data.token;
        } else {
            showNotification(`Failed to generate token: ${result.error}`, 'error');
            return null;
        }
    }, [copyToClipboard, showNotification]);

    useEffect(() => {
        loadData();
    }, [loadData]);

    const token = generatedToken || apiKey;
    const hasProviders = providers.length > 0;

    return {
        showTokenModal,
        setShowTokenModal,
        token,
        generateToken,
        showNotification,
        copyToClipboard,
        providers,
        loading,
        hasProviders,
        // Notifications render through the global NotificationProvider; this
        // always-closed stub keeps PageLayout's `notification` prop compiling.
        notification: { open: false },
        loadProviders,
    };
};

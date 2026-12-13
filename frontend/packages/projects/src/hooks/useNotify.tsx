import { createContext, useContext, type ReactNode } from 'react';
import { NotificationProvider as ToastStack } from '@tingly/ui/components/NotificationProvider';
import { notify, type NotifySeverity } from '@tingly/ui/utils/notify';

export type Severity = NotifySeverity;
export type Notify = (message: string, severity?: Severity) => void;

const Ctx = createContext<Notify>(() => {});
const show: Notify = (message, severity = 'info') => notify.show(severity, message);

/** Keep Projects' message-first API, backed by the same stack as the host. */
export function NotificationProvider({ children }: { children: ReactNode }) {
    return <Ctx.Provider value={show}><ToastStack>{children}</ToastStack></Ctx.Provider>;
}

export function HostNotifyProvider({ notify, children }: { notify: Notify; children: ReactNode }) {
    return <Ctx.Provider value={notify}>{children}</Ctx.Provider>;
}

export const useNotify = () => useContext(Ctx);

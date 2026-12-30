/**
 * Global notification store — a framework-agnostic singleton that any code
 * (components, hooks, contexts, plain modules) can push notifications into.
 *
 * Rendering is handled by NotificationProvider (see components/feedback/NotificationProvider.tsx),
 * which subscribes to this store and renders a stacked, antd-style toast list.
 */

export type NotifySeverity = 'success' | 'error' | 'warning' | 'info';

export interface NotifyNavigation {
  label: string;
  closeLabel: string;
  onClick: () => void;
  onDismiss?: () => void;
}

export interface NotifyOptions {
  navigation?: NotifyNavigation;
  /** Optional bold heading shown above the message. */
  title?: string;
  /** Auto-dismiss delay in ms. 0 (or negative) keeps the toast until dismissed. */
  duration?: number;
  /** Stable id — pushing again with the same key updates the existing toast. */
  key?: string;
}

export interface NotifyItem {
  navigation?: NotifyNavigation;
  revision: number;
  id: string;
  severity: NotifySeverity;
  message: string;
  title?: string;
  duration: number;
  createdAt: number;
}

const MAX_VISIBLE = 5;

const DEFAULT_DURATION: Record<NotifySeverity, number> = {
  success: 3500,
  info: 3500,
  warning: 5000,
  // Errors must never vanish on their own: they require an explicit user
  // action, and their text is what the user copies out to report a problem.
  error: 0,
};

let items: NotifyItem[] = [];
let counter = 0;
const listeners = new Set<() => void>();

function emit(): void {
  for (const listener of listeners) listener();
}

export function subscribeNotify(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getNotifyItems(): NotifyItem[] {
  return items;
}

export function pushNotify(
  severity: NotifySeverity,
  message: string,
  options?: NotifyOptions,
): string {
  const revision = counter++;
  const id = options?.key ?? `notify-${Date.now()}-${revision}`;
  const item: NotifyItem = {
    id,
    revision,
    navigation: options?.navigation,
    severity,
    message,
    title: options?.title,
    // Enforced centrally so no caller can accidentally re-introduce a
    // self-dismissing error toast (even with an explicit duration).
    duration: severity === 'error' ? 0 : (options?.duration ?? DEFAULT_DURATION[severity]),
    createdAt: Date.now(),
  };
  const existingIndex = items.findIndex((i) => i.id === id);
  if (existingIndex >= 0) {
    items[existingIndex].navigation?.onDismiss?.();
    items = items.map((i, idx) => (idx === existingIndex ? item : i));
  } else {
    // Prefer evicting a transient toast over a persistent error.
    if (items.length >= MAX_VISIBLE) {
      const oldest = items.find(i => i.duration > 0);
      if (!oldest && item.duration > 0) {
        item.navigation?.onDismiss?.();
        return id;
      }
      const removed = oldest ?? items[0];
      removed.navigation?.onDismiss?.();
      items = items.filter(i => i !== removed);
    }
    items = [...items, item];
  }
  emit();
  return id;
}

export function dismissNotify(id: string): void {
  const next = items.filter((i) => i.id !== id);
  if (next.length !== items.length) {
    items.find(i => i.id === id)?.navigation?.onDismiss?.();
    items = next;
    emit();
  }
}

export function clearNotify(): void {
  if (items.length > 0) {
    items.forEach(i => i.navigation?.onDismiss?.());
    items = [];
    emit();
  }
}

export const notify = {
  show: (severity: NotifySeverity, message: string, options?: NotifyOptions) =>
    pushNotify(severity, message, options),
  success: (message: string, options?: NotifyOptions) => pushNotify('success', message, options),
  error: (message: string, options?: NotifyOptions) => pushNotify('error', message, options),
  warning: (message: string, options?: NotifyOptions) => pushNotify('warning', message, options),
  info: (message: string, options?: NotifyOptions) => pushNotify('info', message, options),
  dismiss: dismissNotify,
  clear: clearNotify,
};

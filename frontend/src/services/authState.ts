// Simple auth failure notification for API layer
// This allows API to notify AuthContext about 401 without managing state

type AuthFailureCallback = () => void;
const listeners: AuthFailureCallback[] = [];

export const USER_TOKEN_KEY = 'user_auth_token';
export const VALIDATE_PATH = '/api/v1/auth/validate';

export const authEvents = {
  // Subscribe to auth failure events (401 responses)
  onAuthFailure: (callback: AuthFailureCallback) => {
    listeners.push(callback);
    // Return unsubscribe function
    return () => {
      const index = listeners.indexOf(callback);
      if (index > -1) {
        listeners.splice(index, 1);
      }
    };
  },

  // Notify listeners that auth failed (401 occurred)
  notifyAuthFailure: () => {
    listeners.forEach(fn => fn());
  },
};

let recheck: Promise<void> | null = null;

/**
 * Called with every control-API response. A 401 on a request that carried a
 * user token means that token may have gone stale (reset in another browser,
 * from the CLI, or a different install now answers on this port). A 401 alone
 * is not proof: the request may have left before another tab stored a fresh
 * token, so confirm against the validate endpoint with the token stored now
 * and only then tell AuthContext, which asks the user to log in again instead
 * of leaving each component to fail on its own. Concurrent 401s share one check.
 */
export const reportResponse = (url: string, authorization: string | null, status: number): void => {
  if (status !== 401 || !authorization || recheck) return;
  let source: URL;
  try {
    source = new URL(url, window.location.href);
  } catch {
    return;
  }
  // The login and startup checks read validate's own 401 themselves.
  if (source.pathname === VALIDATE_PATH) return;
  const target = new URL(VALIDATE_PATH, source);
  const stored = localStorage.getItem(USER_TOKEN_KEY);
  const header = stored ? `Bearer ${stored}` : authorization;
  recheck = fetch(target.toString(), { headers: { Authorization: header } })
    .then((res) => {
      if (res.status === 401) authEvents.notifyAuthFailure();
    })
    // A network error says nothing about the token.
    .catch(() => {})
    .finally(() => {
      recheck = null;
    });
};

/** Test hook: wait for an in-flight token recheck. */
export const settleAuthRecheck = (): Promise<void> => recheck ?? Promise.resolve();

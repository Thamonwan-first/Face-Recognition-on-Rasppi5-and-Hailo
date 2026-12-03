let accessToken = null;
let accessTokenExpiresAt = 0;
let refreshPromise = null;
let initializationPromise = null;
const authChannel = typeof BroadcastChannel !== 'undefined'
  ? new BroadcastChannel('attendance-dashboard-auth')
  : null;

function tokenExpiry(token) {
  try {
    const payload = token.split('.')[1].replace(/-/g, '+').replace(/_/g, '/');
    return JSON.parse(atob(payload)).exp * 1000;
  } catch {
    return 0;
  }
}

export function setAccessToken(token) {
  accessToken = token || null;
  accessTokenExpiresAt = accessToken ? tokenExpiry(accessToken) : 0;
}

export async function refreshAccessToken() {
  if (refreshPromise) return refreshPromise;

  const refresh = async () => {
    const response = await fetch('/auth/refresh', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
    });

    if (response.status === 401) {
      setAccessToken(null);
      return null;
    }
    if (!response.ok) {
      throw new Error(`Unable to refresh session (HTTP ${response.status})`);
    }

    const data = await response.json();
    setAccessToken(data.access_token);
    if (data.user) localStorage.setItem('user', JSON.stringify(data.user));
    return accessToken;
  };
  const lockManager = globalThis.navigator?.locks;
  refreshPromise = lockManager
    ? lockManager.request('attendance-dashboard-refresh', { mode: 'exclusive' }, refresh)
    : refresh();

  try {
    return await refreshPromise;
  } finally {
    refreshPromise = null;
  }
}

export function initializeSession() {
  if (!initializationPromise) {
    initializationPromise = refreshAccessToken().finally(() => {
      initializationPromise = null;
    });
  }
  return initializationPromise;
}

export async function getAccessToken() {
  if (accessToken && accessTokenExpiresAt > Date.now() + 30_000) {
    return accessToken;
  }
  return refreshAccessToken();
}

export function clearAccessToken() {
  setAccessToken(null);
  localStorage.removeItem('token');
}

export function announceSessionEnded() {
  authChannel?.postMessage({ type: 'session-ended' });
}

export function subscribeSessionEnded(handler) {
  if (!authChannel) return () => {};
  const listener = (event) => {
    if (event.data?.type === 'session-ended') handler();
  };
  authChannel.addEventListener('message', listener);
  return () => authChannel.removeEventListener('message', listener);
}

export async function logoutRequest() {
  try {
    const response = await fetch('/auth/logout', {
      method: 'POST',
      credentials: 'same-origin',
      headers: accessToken ? { Authorization: `Bearer ${accessToken}` } : {},
    });
    if (!response.ok && response.status !== 401) {
      throw new Error(`Unable to revoke session (HTTP ${response.status})`);
    }
  } finally {
    clearAccessToken();
  }
}

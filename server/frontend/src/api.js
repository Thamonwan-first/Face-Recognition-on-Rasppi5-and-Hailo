import { announceSessionEnded, clearAccessToken, getAccessToken, refreshAccessToken } from './auth';

const API_BASE = '';
const publicPaths = new Set(['/auth/login', '/api/auth/login']);

async function fetchRequest(method, path, body, isFormData, token) {
  const headers = {};
  if (!isFormData) headers['Content-Type'] = 'application/json';
  if (token) headers.Authorization = `Bearer ${token}`;

  const options = {
    method,
    headers,
    credentials: 'same-origin',
  };
  if (body !== null && body !== undefined) {
    options.body = isFormData ? body : JSON.stringify(body);
  }
  return fetch(`${API_BASE}${path}`, options);
}

function notifyExpiredSession() {
  clearAccessToken();
  localStorage.removeItem('user');
  localStorage.removeItem('attendance-session-last-activity');
  announceSessionEnded();
  window.dispatchEvent(new Event('auth:expired'));
}

async function request(method, path, body = null, isFormData = false) {
  const isPublic = publicPaths.has(path);
  let token = isPublic ? null : await getAccessToken();

  if (!isPublic && !token) {
    notifyExpiredSession();
    throw new Error('Session expired');
  }

  let response = await fetchRequest(method, path, body, isFormData, token);
  if (response.status === 401 && !isPublic) {
    token = await refreshAccessToken();
    if (!token) {
      notifyExpiredSession();
      throw new Error('Session expired');
    }
    response = await fetchRequest(method, path, body, isFormData, token);
  }

  const data = response.status === 204 ? null : await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(data?.error || `HTTP ${response.status}`);
  }
  return data;
}

export const api = {
  get: (path) => request('GET', path),
  post: (path, body, isFormData = false) => request('POST', path, body, isFormData),
  put: (path, body) => request('PUT', path, body),
  del: (path) => request('DELETE', path),
};

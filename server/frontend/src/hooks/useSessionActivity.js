import { useEffect } from 'react';
import { useAuth } from '../AuthContext';
import { api } from '../api';

const IDLE_TIMEOUT_MS = 15 * 60 * 1000;
const ACTIVITY_REPORT_INTERVAL_MS = 60 * 1000;
const ACTIVITY_STORAGE_KEY = 'attendance-session-last-activity';

export function useSessionActivity() {
  const { status, logout } = useAuth();

  useEffect(() => {
    if (status !== 'authenticated') return undefined;

    let idleTimer;
    let lastReportedAt = 0;
    let lastBroadcastAt = 0;
    let lastActivityAt = Date.now();
    let loggingOut = false;

    const resetIdleTimer = (activityAt) => {
      if (activityAt <= lastActivityAt) return;
      lastActivityAt = activityAt;
      window.clearTimeout(idleTimer);
      idleTimer = window.setTimeout(expireSession, Math.max(0, activityAt + IDLE_TIMEOUT_MS - Date.now()));
    };

    const expireSession = async () => {
      if (loggingOut) return;
      loggingOut = true;
      try {
        await logout();
      } catch (err) {
        console.error('Failed to revoke idle session:', err);
      } finally {
        window.location.replace('/login');
      }
    };

    const recordActivity = () => {
      const now = Date.now();
      resetIdleTimer(now);
      if (now - lastBroadcastAt >= 2000) {
        lastBroadcastAt = now;
        localStorage.setItem(ACTIVITY_STORAGE_KEY, String(now));
      }
      if (now - lastReportedAt >= ACTIVITY_REPORT_INTERVAL_MS) {
        lastReportedAt = now;
        api.post('/api/auth/activity').catch((err) => {
          console.error('Failed to report session activity:', err);
        });
      }
    };

    const handleStorage = (event) => {
      if (event.key === ACTIVITY_STORAGE_KEY && event.newValue) {
        resetIdleTimer(Number(event.newValue));
      }
    };
    const handleVisibility = () => {
      if (document.visibilityState === 'visible') {
        resetIdleTimer(Number(localStorage.getItem(ACTIVITY_STORAGE_KEY)) || 0);
      }
    };

    const activityEvents = ['pointerdown', 'keydown', 'touchstart', 'scroll', 'input'];
    activityEvents.forEach((eventName) => {
      window.addEventListener(eventName, recordActivity, { passive: true });
    });
    window.addEventListener('storage', handleStorage);
    document.addEventListener('visibilitychange', handleVisibility);
    idleTimer = window.setTimeout(expireSession, IDLE_TIMEOUT_MS);

    return () => {
      window.clearTimeout(idleTimer);
      window.removeEventListener('storage', handleStorage);
      document.removeEventListener('visibilitychange', handleVisibility);
      activityEvents.forEach((eventName) => {
        window.removeEventListener(eventName, recordActivity);
      });
    };
  }, [status, logout]);
}

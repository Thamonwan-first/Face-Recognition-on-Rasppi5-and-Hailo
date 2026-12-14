import { createContext, createElement, useContext, useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../api';
import { getAccessToken } from '../auth';

const RECONNECT_DELAY_MS = 3000;
const RealtimeStatusContext = createContext(false);

const ATTENDANCE_QUERY_KEYS = [
  'attendance_pairs',
  'attendance_summary',
  'attendance_events',
  'unrecognized_scans',
];

export function RealtimeProvider({ children }) {
  const isConnected = useRealtime();
  return createElement(
    RealtimeStatusContext.Provider,
    { value: isConnected },
    children,
  );
}

export function useRealtimeStatus() {
  return useContext(RealtimeStatusContext);
}

export function useRealtime() {
  const queryClient = useQueryClient();
  const [isConnected, setIsConnected] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    let reconnectTimeout;

    const invalidateAttendanceQueries = () => {
      ATTENDANCE_QUERY_KEYS.forEach((queryKey) => {
        queryClient.invalidateQueries({ queryKey: [queryKey] });
      });
    };

    const invalidateEvent = (eventName) => {
      const queries = {
        attendance: ATTENDANCE_QUERY_KEYS,
        device: ['devices', 'devices_status'],
        enrollment: ['enrollment_jobs', 'pending_enrollments', 'users'],
        meeting: ['meetings', 'meeting_attendees'],
      };
      (queries[eventName] || []).forEach((queryKey) => {
        queryClient.invalidateQueries({ queryKey: [queryKey] });
      });
    };

    const consumeStream = async () => {
      const accessToken = await getAccessToken();
      if (!accessToken) return;

      const response = await fetch('/api/realtime/stream', {
        headers: { Authorization: `Bearer ${accessToken}` },
        signal: controller.signal,
      });
      if (response.status === 401) {
        await api.get('/api/auth/me');
        return;
      }
      if (!response.ok) {
        throw new Error(`Realtime stream failed (HTTP ${response.status})`);
      }
      if (!response.body) {
        throw new Error('Realtime stream response has no body');
      }

      setIsConnected(true);
      invalidateAttendanceQueries();

      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';
      try {
        while (!controller.signal.aborted) {
          const { value, done } = await reader.read();
          if (done) return;
          buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
          const events = buffer.split('\n\n');
          buffer = events.pop() || '';
          for (const eventText of events) {
            const lines = eventText.split('\n');
            const eventName = lines
              .find((line) => line.startsWith('event:'))
              ?.slice(6).trim();
            if (eventName) {
              invalidateEvent(eventName);
              if (eventName === 'device') {
                const dataRaw = lines
                  .filter((line) => line.startsWith('data:'))
                  .map((line) => line.slice(5).trim())
                  .join('\n');
                if (dataRaw) {
                  try {
                    const payload = JSON.parse(dataRaw);
                    if (payload?.device_id && (payload.cpu_temp !== undefined || payload.fps !== undefined)) {
                      window.dispatchEvent(new CustomEvent('device:metrics', { detail: payload }));
                    }
                  } catch {
                    // ignore malformed SSE JSON payload
                  }
                }
              }
            }
          }
        }
      } finally {
        setIsConnected(false);
        reader.releaseLock();
      }
    };

    const connect = async () => {
      try {
        await consumeStream();
      } catch (err) {
        if (!controller.signal.aborted) {
          setIsConnected(false);
          console.error('Realtime connection failed:', err);
        }
      }
      if (!controller.signal.aborted) {
        reconnectTimeout = window.setTimeout(connect, RECONNECT_DELAY_MS);
      }
    };

    connect();
    return () => {
      controller.abort();
      window.clearTimeout(reconnectTimeout);
    };
  }, [queryClient]);

  return isConnected;
}

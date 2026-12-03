import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../api';
import { getAccessToken } from '../auth';

const RECONNECT_DELAY_MS = 3000;

export function useRealtime() {
  const queryClient = useQueryClient();

  useEffect(() => {
    const controller = new AbortController();
    let reconnectTimeout;

    const invalidateEvent = (eventName) => {
      const queries = {
        attendance: ['attendance_pairs', 'attendance_summary', 'attendance_events'],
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
            const eventName = eventText.split('\n')
              .find((line) => line.startsWith('event:'))
              ?.slice(6).trim();
            if (eventName) invalidateEvent(eventName);
          }
        }
      } finally {
        reader.releaseLock();
      }
    };

    const connect = async () => {
      try {
        await consumeStream();
      } catch (err) {
        if (!controller.signal.aborted) {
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
}

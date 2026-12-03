import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import {
  announceSessionEnded,
  clearAccessToken,
  initializeSession,
  logoutRequest,
  setAccessToken,
  subscribeSessionEnded,
} from './auth';

const AuthContext = createContext(null);

function readStoredUser() {
  try {
    const value = localStorage.getItem('user');
    return value ? JSON.parse(value) : null;
  } catch {
    return null;
  }
}

export function AuthProvider({ children }) {
  const [status, setStatus] = useState('checking');
  const [user, setUser] = useState(readStoredUser);
  const [error, setError] = useState('');

  useEffect(() => {
    let active = true;
    localStorage.removeItem('token');
    initializeSession()
      .then((token) => {
        if (active) {
          if (!token) {
            localStorage.removeItem('user');
            setUser(null);
          } else {
            setUser(readStoredUser());
          }
          setStatus(token ? 'authenticated' : 'unauthenticated');
        }
      })
      .catch((err) => {
        if (active) {
          setError(err.message || 'ตรวจสอบสถานะการเข้าสู่ระบบไม่สำเร็จ');
          setStatus('error');
        }
      });

    const handleExpired = () => {
      clearAccessToken();
      localStorage.removeItem('user');
      localStorage.removeItem('attendance-session-last-activity');
      setUser(null);
      setStatus('unauthenticated');
    };
    window.addEventListener('auth:expired', handleExpired);
    const unsubscribeSessionEnded = subscribeSessionEnded(handleExpired);

    return () => {
      active = false;
      window.removeEventListener('auth:expired', handleExpired);
      unsubscribeSessionEnded();
    };
  }, []);

  const completeLogin = useCallback((data) => {
    if (!data.access_token) throw new Error('เซิร์ฟเวอร์ไม่ได้ส่ง Access Token กลับมา');
    setAccessToken(data.access_token);
    const nextUser = data.user || data.admin || null;
    if (nextUser) {
      localStorage.setItem('user', JSON.stringify(nextUser));
    }
    setUser(nextUser);
    setStatus('authenticated');
    setError('');
  }, []);

  const logout = useCallback(async () => {
    try {
      await logoutRequest();
    } finally {
      announceSessionEnded();
      localStorage.removeItem('user');
      localStorage.removeItem('attendance-session-last-activity');
      setUser(null);
      setStatus('unauthenticated');
    }
  }, []);

  const value = useMemo(() => ({
    status,
    user,
    error,
    completeLogin,
    logout,
    retryInitialization: () => {
      setError('');
      setStatus('checking');
      initializeSession()
        .then((token) => {
          if (token) setUser(readStoredUser());
          setStatus(token ? 'authenticated' : 'unauthenticated');
        })
        .catch((err) => {
          setError(err.message || 'ตรวจสอบสถานะการเข้าสู่ระบบไม่สำเร็จ');
          setStatus('error');
        });
    },
  }), [status, user, error, completeLogin, logout]);

  if (status === 'checking') {
    return <div role="status" style={{ padding: '2rem', textAlign: 'center' }}>กำลังตรวจสอบการเข้าสู่ระบบ...</div>;
  }
  if (status === 'error') {
    return (
      <div role="alert" style={{ padding: '2rem', textAlign: 'center' }}>
        <p>{error}</p>
        <button type="button" onClick={value.retryInitialization}>ลองอีกครั้ง</button>
      </div>
    );
  }

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error('useAuth must be used within AuthProvider');
  return value;
}

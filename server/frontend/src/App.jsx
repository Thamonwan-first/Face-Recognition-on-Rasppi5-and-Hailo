import React from 'react';
import { Routes, Route, Navigate } from 'react-router-dom';
import Sidebar from './components/Sidebar';
import ProtectedRoute from './components/ProtectedRoute';
import { RealtimeProvider } from './hooks/useRealtime';
import LoginPage from './pages/LoginPage';
import DevicesPage from './pages/DevicesPage';
import UsersPage from './pages/UsersPage';
import EnrollmentPage from './pages/EnrollmentPage';
import AttendancePage from './pages/AttendancePage';
import MeetingsPage from './pages/MeetingsPage';
import AuditPage from './pages/AuditPage';
import AdminsPage from './pages/AdminsPage';
import SettingsPage from './pages/SettingsPage';
import { AuthProvider } from './AuthContext';
import { useSessionActivity } from './hooks/useSessionActivity';

function DashboardLayout() {
  useSessionActivity();

  return (
    <RealtimeProvider>
      <div className="app-container">
        <Sidebar />
        <main className="main-content">
          <Routes>
            <Route path="/" element={<Navigate to="/devices" replace />} />
            <Route path="/devices" element={<DevicesPage />} />
            <Route path="/users" element={<UsersPage />} />
            <Route path="/enrollment" element={<EnrollmentPage />} />
            <Route path="/attendance" element={<AttendancePage />} />
            <Route path="/meetings" element={<MeetingsPage />} />
            <Route path="/audit" element={<AuditPage />} />
            <Route path="/admins" element={<AdminsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="*" element={<Navigate to="/devices" replace />} />
          </Routes>
        </main>
      </div>
    </RealtimeProvider>
  );
}

function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/dashboard/login" element={<Navigate to="/login" replace />} />
      <Route path="/dashboard/*" element={<Navigate to="/" replace />} />
      <Route element={<ProtectedRoute />}>
        <Route path="/*" element={<DashboardLayout />} />
      </Route>
    </Routes>
  );
}

export default function App() {
  return (
    <AuthProvider>
      <AppRoutes />
    </AuthProvider>
  );
}

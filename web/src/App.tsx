import type { ReactNode } from 'react';
import { Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { useAuth } from './auth/AuthContext';
import { AppLayout } from './components/layout/AppLayout';
import { Spinner } from './components/ui';
import LoginPage from './pages/LoginPage';
import ChangePasswordPage from './pages/ChangePasswordPage';
import DashboardPage from './pages/DashboardPage';
import ApplyPage from './pages/ApplyPage';
import MyApplicationsPage from './pages/MyApplicationsPage';
import ReviewQueuePage from './pages/ReviewQueuePage';
import NumbersPoolPage from './pages/NumbersPoolPage';
import TemplatesPage from './pages/TemplatesPage';
import TemplateBuilderPage from './pages/TemplateBuilderPage';
import MembersPage from './pages/MembersPage';
import ExportsPage from './pages/ExportsPage';
import AuditLogsPage from './pages/AuditLogsPage';
import AdminUsersPage from './pages/AdminUsersPage';
import AdminWorkspacesPage from './pages/AdminWorkspacesPage';
import AdminTestDataPage from './pages/AdminTestDataPage';

function FullPageLoading() {
  return (
    <div className="min-h-screen page-gradient-bg flex items-center justify-center">
      <div className="overlay-surface rounded-xl px-6 py-4 shadow-md"><Spinner text="正在恢复登录会话…" /></div>
    </div>
  );
}

function RequireAuth({ children, allowPasswordChange = false }: { children: ReactNode; allowPasswordChange?: boolean }) {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading) return <FullPageLoading />;
  if (!user) return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  if (user.must_change_password && !allowPasswordChange) return <Navigate to="/change-password" replace />;
  return <>{children}</>;
}

function RequireSuperAdmin({ children }: { children: ReactNode }) {
  const { user } = useAuth();
  if (!user?.is_super_admin) return <Navigate to="/dashboard" replace />;
  return <>{children}</>;
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/change-password" element={<RequireAuth allowPasswordChange><ChangePasswordPage /></RequireAuth>} />
      <Route element={<RequireAuth><AppLayout /></RequireAuth>}>
        <Route path="/dashboard" element={<DashboardPage />} />
        <Route path="/apply" element={<ApplyPage />} />
        <Route path="/my" element={<MyApplicationsPage />} />
        <Route path="/review" element={<ReviewQueuePage />} />
        <Route path="/numbers" element={<NumbersPoolPage />} />
        <Route path="/templates" element={<TemplatesPage />} />
        <Route path="/templates/builder" element={<TemplateBuilderPage />} />
        <Route path="/members" element={<MembersPage />} />
        <Route path="/exports" element={<ExportsPage />} />
        <Route path="/audit" element={<AuditLogsPage />} />
        <Route path="/admin/users" element={<RequireSuperAdmin><AdminUsersPage /></RequireSuperAdmin>} />
        <Route path="/admin/workspaces" element={<RequireSuperAdmin><AdminWorkspacesPage /></RequireSuperAdmin>} />
        <Route path="/admin/audit" element={<RequireSuperAdmin><AuditLogsPage globalMode /></RequireSuperAdmin>} />
        <Route path="/admin/test-data" element={<RequireSuperAdmin><AdminTestDataPage /></RequireSuperAdmin>} />
      </Route>
      <Route path="/" element={<Navigate to="/dashboard" replace />} />
      <Route path="*" element={<Navigate to="/dashboard" replace />} />
    </Routes>
  );
}

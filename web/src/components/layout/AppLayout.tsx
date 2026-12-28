import { useState } from 'react';
import type { ReactNode } from 'react';
import { NavLink, Navigate, Outlet, useLocation } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Building2, ClipboardCheck, Download, FileCode2, FilePlus2, FileStack, Layers, LayoutDashboard,
  LogOut, ScrollText, ShieldCheck, Sparkles, UserCog, Users,
} from 'lucide-react';
import { apiRequest } from '../../api/client';
import { useAuth } from '../../auth/AuthContext';
import type { WorkspaceInfo } from '../../types';
import { Button, Select } from '../ui';

export function useWorkspaceDetail(enabled = true) {
  const { currentWorkspaceId } = useAuth();
  return useQuery({
    queryKey: ['workspace-info', currentWorkspaceId],
    queryFn: () => apiRequest<WorkspaceInfo>('/workspaces/' + currentWorkspaceId),
    enabled: enabled && Boolean(currentWorkspaceId),
  });
}

const titles: Array<{ path: string; title: string; icon: ReactNode }> = [
  { path: '/dashboard', title: '工作台', icon: <LayoutDashboard size={18} /> },
  { path: '/apply', title: '申请文号', icon: <FilePlus2 size={18} /> },
  { path: '/my', title: '我的申请', icon: <FileCode2 size={18} /> },
  { path: '/review', title: '审核队列', icon: <ClipboardCheck size={18} /> },
  { path: '/numbers', title: '号码池', icon: <Layers size={18} /> },
  { path: '/templates', title: '文号模板', icon: <FileStack size={18} /> },
  { path: '/members', title: '成员与角色', icon: <Users size={18} /> },
  { path: '/exports', title: '导出中心', icon: <Download size={18} /> },
  { path: '/audit', title: '审计日志', icon: <ScrollText size={18} /> },
  { path: '/admin/users', title: '全局用户管理', icon: <UserCog size={18} /> },
  { path: '/admin/workspaces', title: '工作区管理', icon: <Building2 size={18} /> },
  { path: '/admin/audit', title: '全局审计日志', icon: <ShieldCheck size={18} /> },
  { path: '/admin/test-data', title: '生成测试数据', icon: <Sparkles size={18} /> },
];

export function AppLayout() {
  const { user, loading, workspaces, currentWorkspaceId, currentWorkspace, selectWorkspace, logout } = useAuth();
  const location = useLocation();
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  if (loading) {
    return (
      <div className="page-gradient-bg min-h-screen flex items-center justify-center text-slate-500 text-sm">正在载入会话与权限…</div>
    );
  }
  if (!user) return <Navigate to="/login" state={{ from: location.pathname }} replace />;
  if (user.must_change_password) return <Navigate to="/change-password" replace />;

  const isAdmin = Boolean(currentWorkspace?.can_manage || user.is_super_admin);
  const canReview = Boolean(currentWorkspace?.can_review);
  const currentPage = titles.filter((t) => location.pathname === t.path || (t.path === '/templates' && location.pathname.startsWith('/templates'))).slice(-1)[0];
  const currentTitle = currentPage?.title || '公文文号分发平台';
  const currentIcon = currentPage?.icon || <FileStack size={18} />;
  const roleLabels: string[] = [];
  if (user.is_super_admin) roleLabels.push('超级管理员');
  if ((currentWorkspace?.roles || []).indexOf('workspace_admin') >= 0) roleLabels.push('工作区管理员');
  if ((currentWorkspace?.roles || []).indexOf('reviewer') >= 0) roleLabels.push('审核员');
  if (currentWorkspace?.is_member && roleLabels.length === 0) roleLabels.push('普通成员');
  const secondaryLabel = roleLabels.filter((r) => r !== user.display_name).join(' · ') || ('@' + user.username);

  const navItem = (to: string, icon: ReactNode, label: string) => (
    <NavLink key={to} to={to} onClick={() => setMobileMenuOpen(false)} className={({ isActive }) => 'shell-nav-link' + (isActive ? ' active' : '')}>
      <span className="mr-2 flex items-center">{icon}</span>{label}
    </NavLink>
  );

  const isBuilder = location.pathname.startsWith('/templates/builder');
  return (
    <div className="page-gradient-bg shell-layout">
      <aside className="shell-sidebar glass-sidebar">
        <div className="h-12 shrink-0 px-3 border-b border-slate-200/60 flex items-center justify-between">
          <div className="flex items-center min-w-0">
            <div className="h-7 w-7 shrink-0 rounded-lg bg-blue-600 text-white flex items-center justify-center shadow-sm mr-2">
              <FileStack size={15} />
            </div>
            <div className="font-bold text-[18px] tracking-tight text-slate-900 leading-none whitespace-nowrap">文号分发平台</div>
          </div>
          <button type="button" className="md:hidden btn btn-ghost px-2" onClick={() => setMobileMenuOpen(!mobileMenuOpen)} aria-label="展开菜单">☰</button>
        </div>
        <nav className={'px-2.5 py-3 stack-4 overflow-y-auto flex-1 ' + (mobileMenuOpen ? '' : '')}>
          {navItem('/dashboard', <LayoutDashboard size={17} />, '工作台')}
          {navItem('/apply', <FilePlus2 size={17} />, '申请文号')}
          {navItem('/my', <FileCode2 size={17} />, '我的申请')}
          {canReview && navItem('/review', <ClipboardCheck size={17} />, '审核队列')}
          {navItem('/numbers', <Layers size={17} />, '号码池')}
          {navItem('/templates', <FileStack size={17} />, '文号模板')}
          {isAdmin && (
            <>
              <div className="px-2.5 pt-3.5 pb-1 text-[10.5px] font-semibold text-slate-400 tracking-wider">工作区管理</div>
              {navItem('/members', <Users size={17} />, '成员与角色')}
              {navItem('/exports', <Download size={17} />, '导出中心')}
              {navItem('/audit', <ScrollText size={17} />, '审计日志')}
            </>
          )}
          {user.is_super_admin && (
            <>
              <div className="px-2.5 pt-3.5 pb-1 text-[10.5px] font-semibold text-slate-400 tracking-wider">系统管理</div>
              {navItem('/admin/users', <UserCog size={17} />, '用户与超管')}
              {navItem('/admin/workspaces', <Building2 size={17} />, '工作区管理')}
              {navItem('/admin/audit', <ShieldCheck size={17} />, '全局审计')}
              {navItem('/admin/test-data', <Sparkles size={17} />, '生成测试数据')}
            </>
          )}
        </nav>
      </aside>

      <div className="shell-main">
        <header className="glass-header sticky top-0 z-20 px-5 h-12 flex items-center justify-between">
          <div className="flex items-center min-w-0">
            <span className="mr-2 flex items-center text-blue-600 shrink-0">{currentIcon}</span>
            <span className="text-[18px] font-bold tracking-tight text-slate-900 whitespace-nowrap leading-none">{currentTitle}</span>
          </div>
          <div className="flex items-center inline-12">
            {workspaces.length > 0 ? (
              <div className="flex items-center">
                <Building2 size={15} className="text-slate-500 mr-1.5" />
                <Select
                  aria-label="切换工作区"
                  compact
                  className="w-[300px] xl:w-[380px] bg-white"
                  value={currentWorkspaceId}
                  onChange={(e) => selectWorkspace(e.target.value)}
                >
                  {workspaces.map((w) => (
                    <option key={w.id} value={w.id}>
                      {w.name}{w.is_member ? '' : '（跨区管理）'}
                    </option>
                  ))}
                </Select>
              </div>
            ) : (
              <span className="text-xs text-slate-500">尚未加入工作区</span>
            )}
            <div className="h-5 w-px bg-slate-200" />
            <div className="flex items-center whitespace-nowrap">
              <span className="text-sm font-semibold text-slate-800">{user.display_name}</span>
              <span className="ml-2 text-xs text-slate-500">{secondaryLabel}</span>
            </div>
            <Button variant="ghost" size="sm" onClick={logout} title="退出登录">
              <LogOut size={14} className="mr-1" />退出
            </Button>
          </div>
        </header>
        <main className={isBuilder ? 'shell-content shell-content-builder' : 'shell-content'}>
          <Outlet />
        </main>
      </div>
    </div>
  );
}

import { useState } from 'react';
import type { ReactNode } from 'react';
import { NavLink, Navigate, Outlet, useLocation } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Building2, ClipboardCheck, Download, FileCode2, FilePlus2, FileStack, Layers, LayoutDashboard,
  LogOut, ScrollText, ShieldCheck, UserCog, Users,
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

const titles: Array<[string, string]> = [
  ['/dashboard', '工作台'],
  ['/apply', '申请文号'],
  ['/my', '我的申请'],
  ['/review', '审核队列'],
  ['/numbers', '号码池'],
  ['/templates', '文号模板'],
  ['/members', '成员与角色'],
  ['/exports', '导出中心'],
  ['/audit', '审计日志'],
  ['/admin/users', '全局用户管理'],
  ['/admin/workspaces', '工作区管理'],
  ['/admin/audit', '全局审计日志'],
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
  const currentTitle = titles.filter(([p]) => location.pathname === p || (p === '/templates' && location.pathname.startsWith('/templates'))).slice(-1)[0]?.[1] || '公文文号分发平台';
  const roleLabels: string[] = [];
  if (user.is_super_admin) roleLabels.push('超级管理员');
  if ((currentWorkspace?.roles || []).indexOf('workspace_admin') >= 0) roleLabels.push('工作区管理员');
  if ((currentWorkspace?.roles || []).indexOf('reviewer') >= 0) roleLabels.push('审核员');
  if (currentWorkspace?.is_member && roleLabels.length === 0) roleLabels.push('普通成员');

  const navItem = (to: string, icon: ReactNode, label: string) => (
    <NavLink key={to} to={to} onClick={() => setMobileMenuOpen(false)} className={({ isActive }) => 'shell-nav-link' + (isActive ? ' active' : '')}>
      <span className="mr-2.5 flex items-center">{icon}</span>{label}
    </NavLink>
  );

  return (
    <div className="page-gradient-bg shell-layout">
      <aside className="shell-sidebar glass-sidebar">
        <div className="px-5 pt-5 pb-4 border-b border-slate-200/60 flex items-center justify-between">
          <div className="flex items-center">
            <div className="h-10 w-10 rounded-xl bg-blue-600 text-white flex items-center justify-center shadow-sm mr-3">
              <FileStack size={21} />
            </div>
            <div>
              <div className="font-semibold text-[15px] text-slate-900 leading-tight">文号分发平台</div>
              <div className="text-[11px] text-slate-500 mt-0.5 whitespace-nowrap">DocNum Hub · 文号管理</div>
            </div>
          </div>
          <button type="button" className="md:hidden btn btn-ghost px-2" onClick={() => setMobileMenuOpen(!mobileMenuOpen)} aria-label="展开菜单">☰</button>
        </div>
        <nav className={'px-3 py-4 stack-4 overflow-y-auto flex-1 ' + (mobileMenuOpen ? '' : '')}>
          {navItem('/dashboard', <LayoutDashboard size={17} />, '工作台')}
          {navItem('/apply', <FilePlus2 size={17} />, '申请文号')}
          {navItem('/my', <FileCode2 size={17} />, '我的申请')}
          {canReview && navItem('/review', <ClipboardCheck size={17} />, '审核队列')}
          {navItem('/numbers', <Layers size={17} />, '号码池')}
          {navItem('/templates', <FileStack size={17} />, '文号模板')}
          {isAdmin && (
            <>
              <div className="px-3 pt-4 pb-1.5 text-[11px] font-semibold text-slate-400 tracking-wider">工作区管理</div>
              {navItem('/members', <Users size={17} />, '成员与角色')}
              {navItem('/exports', <Download size={17} />, '导出中心')}
              {navItem('/audit', <ScrollText size={17} />, '审计日志')}
            </>
          )}
          {user.is_super_admin && (
            <>
              <div className="px-3 pt-4 pb-1.5 text-[11px] font-semibold text-slate-400 tracking-wider">系统管理</div>
              {navItem('/admin/users', <UserCog size={17} />, '用户与超管')}
              {navItem('/admin/workspaces', <Building2 size={17} />, '工作区管理')}
              {navItem('/admin/audit', <ShieldCheck size={17} />, '全局审计')}
            </>
          )}
        </nav>
        <div className="px-5 py-3.5 border-t border-slate-200/70 text-[11px] text-slate-500">
          兼容 Chrome 82 及以上浏览器
        </div>
      </aside>

      <div className="shell-main">
        <header className="glass-header sticky top-0 z-20 px-7 h-16 flex items-center justify-between">
          <div className="flex items-center">
            <span className="font-medium text-slate-700 text-sm">{currentTitle}</span>
          </div>
          <div className="flex items-center inline-12">
            {workspaces.length > 0 ? (
              <div className="flex items-center">
                <Building2 size={16} className="text-slate-500 mr-2" />
                <Select
                  aria-label="切换工作区"
                  className="w-[240px] py-1.5 text-sm bg-white"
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
            <div className="h-7 w-px bg-slate-200" />
            <div className="text-right">
              <div className="text-sm font-medium text-slate-800 leading-tight">{user.display_name}</div>
              <div className="text-[11px] text-slate-500 mt-0.5">{roleLabels.join(' · ') || user.username}</div>
            </div>
            <Button variant="ghost" size="sm" onClick={logout} title="退出登录">
              <LogOut size={15} className="mr-1" />退出
            </Button>
          </div>
        </header>
        <main className="shell-content">
          <Outlet />
        </main>
      </div>
    </div>
  );
}

import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { apiRequest, getSavedWorkspaceId, getToken, saveWorkspaceId, setToken, setUnauthorizedHandler } from '../api/client';
import type { MeResponse, User, WorkspaceSummary } from '../types';

interface AuthContextValue {
  user: User | null;
  workspaces: WorkspaceSummary[];
  loading: boolean;
  currentWorkspaceId: string;
  currentWorkspace: WorkspaceSummary | null;
  login: (username: string, password: string) => Promise<User>;
  logout: () => Promise<void>;
  refreshMe: () => Promise<void>;
  selectWorkspace: (id: string) => void;
  acceptSession: (token: string, user: User) => void;
}

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [workspaceId, setWorkspaceId] = useState<string>(() => getSavedWorkspaceId());
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();

  const applyMe = useCallback((data: MeResponse) => {
    setUser(data.user);
    setWorkspaces(data.workspaces);
    setWorkspaceId((prev) => {
      const exists = data.workspaces.some((w) => w.id === prev);
      const next = exists ? prev : (data.workspaces.find((w) => w.is_member)?.id || data.workspaces[0]?.id || '');
      saveWorkspaceId(next);
      return next;
    });
  }, []);

  const refreshMe = useCallback(async () => {
    const token = getToken();
    if (!token) {
      setUser(null);
      setWorkspaces([]);
      return;
    }
    const me = await apiRequest<MeResponse>('/auth/me');
    applyMe(me);
  }, [applyMe]);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUser(null);
      setWorkspaces([]);
      setToken('');
      queryClient.clear();
      if (window.location.pathname !== '/login') navigate('/login');
    });
    const token = getToken();
    if (!token) {
      setLoading(false);
      return () => setUnauthorizedHandler(null);
    }
    refreshMe().catch(() => {
      setToken('');
      setUser(null);
      setWorkspaces([]);
    }).then(() => setLoading(false));
    return () => setUnauthorizedHandler(null);
  }, [navigate, queryClient, refreshMe]);

  // 401 跳转时保留登录页全屏背景，同时不在已登录页面触发多余副作用。
  useEffect(() => {
    if (location.pathname === '/login' && !getToken()) {
      // 用户主动回到登录页不强制跳转
    }
  }, [location.pathname]);

  const login = useCallback(async (username: string, password: string) => {
    const data = await apiRequest<{ token: string; user: User }>('/auth/login', {
      method: 'POST',
      body: { username, password },
    });
    setToken(data.token);
    queryClient.clear();
    const me = await apiRequest<MeResponse>('/auth/me');
    applyMe(me);
    return data.user;
  }, [applyMe, queryClient]);

  const logout = useCallback(async () => {
    try {
      await apiRequest('/auth/logout', { method: 'POST' });
    } catch {
      // 本地退出不依赖服务端
    }
    setToken('');
    saveWorkspaceId('');
    setUser(null);
    setWorkspaces([]);
    setWorkspaceId('');
    queryClient.clear();
    navigate('/login');
  }, [navigate, queryClient]);

  const selectWorkspace = useCallback((id: string) => {
    setWorkspaceId(id);
    saveWorkspaceId(id);
    queryClient.clear();
  }, [queryClient]);

  const acceptSession = useCallback((token: string, nextUser: User) => {
    setToken(token);
    setUser(nextUser);
  }, []);

  const currentWorkspace = useMemo(
    () => workspaces.find((w) => w.id === workspaceId) || null,
    [workspaces, workspaceId],
  );

  const value = useMemo(() => ({
    user, workspaces, loading, currentWorkspaceId: workspaceId, currentWorkspace,
    login, logout, refreshMe, selectWorkspace, acceptSession,
  }), [user, workspaces, loading, workspaceId, currentWorkspace, login, logout, refreshMe, selectWorkspace, acceptSession]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used within AuthProvider');
  return ctx;
}

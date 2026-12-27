import { FormEvent, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { KeyRound, Plus, ShieldCheck, ShieldOff } from 'lucide-react';
import { apiRequest, ApiError, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { AdminUserItem, Paged } from '../types';
import {
  AlertBox, Badge, Button, Card, ConfirmModal, CopyButton, EmptyState, Field, Input, Modal, PageHeader, Pagination, PasswordHintList, Select, Spinner, useToast,
} from '../components/ui';

export default function AdminUsersPage() {
  const { user: me, refreshMe } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [qText, setQText] = useState('');
  const [appliedQ, setAppliedQ] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [page, setPage] = useState(1);

  const [createOpen, setCreateOpen] = useState(false);
  const [username, setUsername] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [modalError, setModalError] = useState('');

  const [secretInfo, setSecretInfo] = useState<{ title: string; initialPassword: string; note: string } | null>(null);
  const [resetTarget, setResetTarget] = useState<AdminUserItem | null>(null);
  const [resetPw, setResetPw] = useState('');
  const [statusTarget, setStatusTarget] = useState<AdminUserItem | null>(null);
  const [saTarget, setSaTarget] = useState<AdminUserItem | null>(null);

  const q = useQuery({
    queryKey: ['admin-users', appliedQ, statusFilter, page],
    queryFn: () => {
      const p = new URLSearchParams({ page: String(page), page_size: '20' });
      if (appliedQ) p.set('q', appliedQ);
      if (statusFilter) p.set('status', statusFilter);
      return apiRequest<Paged<AdminUserItem>>('/admin/users?' + p.toString());
    },
  });

  const createUser = async (e: FormEvent) => {
    e.preventDefault();
    setModalError('');
    setLoading(true);
    try {
      const body: Record<string, string> = { username: username.trim(), display_name: displayName.trim() };
      if (password.trim()) body.password = password.trim();
      const res = await apiRequest<{ initial_password?: string }>('/admin/users', { method: 'POST', body });
      setCreateOpen(false);
      setUsername(''); setDisplayName(''); setPassword('');
      qc.invalidateQueries({ queryKey: ['admin-users'] });
      if (res.initial_password) {
        setSecretInfo({ title: '用户创建成功（初始密码只显示一次）', initialPassword: res.initial_password, note: '该用户首次登录后必须修改密码，请将初始密码通过安全渠道告知本人。' });
      } else {
        toast('success', '用户已创建，首次登录需强制改密');
      }
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '创建用户失败');
    } finally {
      setLoading(false);
    }
  };

  const resetPassword = async () => {
    if (!resetTarget) return;
    setModalError('');
    setLoading(true);
    try {
      const res = await apiRequest<{ initial_password: string }>('/admin/users/' + resetTarget.id + '/reset-password', {
        method: 'POST',
        body: { password: resetPw },
      });
      setResetTarget(null);
      setResetPw('');
      setSecretInfo({ title: '密码已重置（新初始密码只显示一次）', initialPassword: res.initial_password, note: '用户所有旧登录会话已吊销，下次登录必须改密。' });
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '重置密码失败');
    } finally {
      setLoading(false);
    }
  };

  const changeStatus = async () => {
    if (!statusTarget) return;
    setLoading(true);
    try {
      const next = statusTarget.status === 'active' ? 'disabled' : 'active';
      await apiRequest('/admin/users/' + statusTarget.id, { method: 'PATCH', body: { status: next } });
      toast('success', next === 'disabled' ? '账号已停用并立即踢下线' : '账号已恢复启用');
      setStatusTarget(null);
      qc.invalidateQueries({ queryKey: ['admin-users'] });
      if (me?.id === statusTarget.id) refreshMe();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '操作失败');
    } finally {
      setLoading(false);
    }
  };

  const toggleSuperAdmin = async () => {
    if (!saTarget) return;
    setLoading(true);
    try {
      const grant = !saTarget.is_super_admin;
      await apiRequest('/admin/users/' + saTarget.id + '/super-admin', { method: grant ? 'POST' : 'DELETE' });
      toast('success', grant ? '已授予超级管理员权限' : '已撤销超级管理员权限');
      const selfChanged = saTarget.id === me?.id;
      setSaTarget(null);
      qc.invalidateQueries({ queryKey: ['admin-users'] });
      if (!selfChanged) {
        // 若操作其他用户不影响当前令牌
      } else if (grant) {
        refreshMe();
      }
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '操作失败');
      setSaTarget(null);
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="stack-16">
      <PageHeader
        title="全局用户管理"
        subtitle="仅超级管理员可创建账号、重置密码、启停账号和授予超管权限"
        actions={<Button variant="primary" onClick={() => { setCreateOpen(true); setModalError(''); }}><Plus size={16} className="mr-1" />新建用户</Button>}
      />

      <Card>
        <form className="p-4 border-b border-slate-200 flex flex-wrap items-end" onSubmit={(e) => { e.preventDefault(); setAppliedQ(qText.trim()); setPage(1); }}>
          <div className="mr-3 mb-2" style={{ width: 260 }}><Field label="搜索用户名或姓名"><Input value={qText} onChange={(e) => setQText(e.target.value)} placeholder="输入关键词" /></Field></div>
          <div className="mr-3 mb-2" style={{ width: 160 }}>
            <Field label="账号状态">
              <Select value={statusFilter} onChange={(e) => { setStatusFilter(e.target.value); setPage(1); }}>
                <option value="">全部状态</option><option value="active">正常</option><option value="disabled">已停用</option>
              </Select>
            </Field>
          </div>
          <Button type="submit" className="mb-2">搜索</Button>
        </form>
        {q.isLoading ? <Spinner /> : q.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead><tr><th>姓名 / 用户名</th><th>角色</th><th>账号状态</th><th>最近登录</th><th>操作</th></tr></thead>
                <tbody>
                  {q.data.items.map((u) => (
                    <tr key={u.id}>
                      <td>
                        <div className="font-medium text-slate-900">{u.display_name}{u.id === me?.id && <span className="ml-1.5 text-xs text-blue-600">（我）</span>}</div>
                        <div className="text-xs text-slate-500">@{u.username}</div>
                      </td>
                      <td>{u.is_super_admin ? <Badge tone="blue">超级管理员</Badge> : <Badge tone="slate">普通账号</Badge>}</td>
                      <td>
                        {u.status === 'active' ? <Badge tone="green">正常</Badge> : <Badge tone="red">已停用</Badge>}
                        {u.must_change_password && <div className="text-[10px] text-amber-700 mt-1">待首次改密</div>}
                      </td>
                      <td className="text-xs text-slate-500">{u.last_login_at ? formatDateTime(u.last_login_at) : '从未登录'}</td>
                      <td>
                        <div className="flex flex-wrap items-center" style={{ marginBottom: -4 }}>
                          <Button size="sm" variant="ghost" className="mb-1 mr-1" onClick={() => { setResetTarget(u); setResetPw(''); setModalError(''); }}><KeyRound size={13} className="mr-1" />重置密码</Button>
                          <Button size="sm" variant="ghost" className="mb-1 mr-1" onClick={() => setSaTarget(u)}>
                            {u.is_super_admin ? <ShieldOff size={13} className="mr-1" /> : <ShieldCheck size={13} className="mr-1" />}
                            {u.is_super_admin ? '撤销超管' : '授予超管'}
                          </Button>
                          <Button size="sm" variant={u.status === 'active' ? 'danger-soft' : 'secondary'} className="mb-1" onClick={() => setStatusTarget(u)}>
                            {u.status === 'active' ? '停用' : '启用'}
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={20} total={q.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="没有找到用户" />}
      </Card>

      <Modal open={createOpen} title="新建平台用户" subtitle="账号创建后即可被加入任意工作区" onClose={() => setCreateOpen(false)} width={520}
        footer={<><Button onClick={() => setCreateOpen(false)} disabled={loading}>取消</Button><Button variant="primary" loading={loading} onClick={() => { document.getElementById('create-user-submit')?.click(); }}>创建账号</Button></>}>
        <form onSubmit={createUser} className="stack-14">
          <button id="create-user-submit" type="submit" className="hidden" aria-hidden="true" tabIndex={-1} />
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <div className="grid-cards-2">
            <Field label="登录用户名" required hint="字母开头，3–32 位字母数字下划线">
              <Input value={username} onChange={(e) => setUsername(e.target.value)} required autoComplete="off" placeholder="如 lisi" />
            </Field>
            <Field label="真实姓名 / 显示名" required>
              <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} required placeholder="如 李四" maxLength={64} />
            </Field>
          </div>
          <Field label="初始密码（留空则由系统自动生成强随机密码）" hint="无论是否自填，用户首次登录都会被强制改密">
            <Input value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" placeholder="留空自动生成" />
          </Field>
          {password && <PasswordHintList value={password} />}
        </form>
      </Modal>

      <Modal open={Boolean(resetTarget)} title="重置用户密码" subtitle={resetTarget ? resetTarget.display_name + '（@' + resetTarget.username + '）' : ''} onClose={() => setResetTarget(null)} width={500}
        footer={<><Button onClick={() => setResetTarget(null)} disabled={loading}>取消</Button><Button variant="danger" loading={loading} onClick={resetPassword}>确认重置</Button></>}>
        <div className="stack-12">
          <AlertBox kind="info">重置后该用户的现有登录令牌立即失效，并标记首次登录必须改密。</AlertBox>
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <Field label="自定义新初始密码（留空自动随机生成）"><Input value={resetPw} onChange={(e) => setResetPw(e.target.value)} autoComplete="off" placeholder="留空自动生成 16 位强密码" /></Field>
          {resetPw && <PasswordHintList value={resetPw} />}
        </div>
      </Modal>

      <Modal open={Boolean(secretInfo)} title={secretInfo?.title || '初始密码'} onClose={() => setSecretInfo(null)} width={520}
        footer={<Button variant="primary" onClick={() => setSecretInfo(null)}>我已妥善保存</Button>}>
        {secretInfo && (
          <div className="stack-14">
            <AlertBox kind="error">安全提示：{secretInfo.note}关闭本弹窗后平台不再提供查看明文密码的能力。</AlertBox>
            <div className="secret-box rounded-xl bg-slate-900 text-white p-4 flex items-center justify-between">
              <code className="text-lg font-mono tracking-wider select-all">{secretInfo.initialPassword}</code>
              <CopyButton text={secretInfo.initialPassword} label="复制密码" />
            </div>
          </div>
        )}
      </Modal>

      <ConfirmModal open={Boolean(statusTarget)} title={statusTarget?.status === 'active' ? '停用该用户账号' : '恢复启用账号'}
        description={statusTarget ? '确认' + (statusTarget.status === 'active' ? '停用' : '启用') + '「' + statusTarget.display_name + '」吗？停用将立即吊销其所有会话。' : ''}
        confirmText="确认" danger={statusTarget?.status === 'active'} loading={loading} onClose={() => setStatusTarget(null)} onConfirm={changeStatus} />

      <ConfirmModal open={Boolean(saTarget)} title={saTarget?.is_super_admin ? '撤销超级管理员' : '授予超级管理员'}
        description={saTarget ? (saTarget.is_super_admin
          ? '确认撤销「' + saTarget.display_name + '」的超级管理员权限？系统将保护最后一个超管不被撤销；撤销自己的超管会使当前登录令牌失效。'
          : '授予后「' + saTarget.display_name + '」将拥有全局工作区、用户、模板与审计管理权限。') : ''}
        confirmText={saTarget?.is_super_admin ? '确认撤销' : '确认授予'} danger={saTarget?.is_super_admin} loading={loading} onClose={() => setSaTarget(null)} onConfirm={toggleSuperAdmin} />
    </div>
  );
}

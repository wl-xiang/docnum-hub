import { FormEvent, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, Pencil } from 'lucide-react';
import { apiRequest, ApiError } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { AdminUserItem, Paged, WorkspaceSummary } from '../types';
import {
  AlertBox, Badge, Button, Card, ConfirmModal, EmptyState, Field, Input, Modal, PageHeader, Spinner, useToast,
} from '../components/ui';

export default function AdminWorkspacesPage() {
  const { refreshMe } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  const [adminIds, setAdminIds] = useState<string[]>([]);
  const [editWs, setEditWs] = useState<WorkspaceSummary | null>(null);
  const [editName, setEditName] = useState('');
  const [editCode, setEditCode] = useState('');
  const [statusTarget, setStatusTarget] = useState<WorkspaceSummary | null>(null);
  const [loading, setLoading] = useState(false);
  const [modalError, setModalError] = useState('');

  const listQ = useQuery({
    queryKey: ['workspaces-list'],
    queryFn: async () => apiRequest<{ items: WorkspaceSummary[] } | WorkspaceSummary[]>('/workspaces').then((r) => Array.isArray(r) ? r : r.items),
  });
  const usersQ = useQuery({
    queryKey: ['admin-users-active-picker'],
    queryFn: () => apiRequest<Paged<AdminUserItem>>('/admin/users?status=active&page_size=100'),
  });

  const submitCreate = async (e: FormEvent) => {
    e.preventDefault();
    setModalError('');
    setLoading(true);
    try {
      await apiRequest('/workspaces', { method: 'POST', body: { name: name.trim(), code: code.trim(), admin_user_ids: adminIds } });
      toast('success', '工作区已创建，默认启用 18:00（Asia/Shanghai）定时导出');
      setCreateOpen(false); setName(''); setCode(''); setAdminIds([]);
      qc.invalidateQueries({ queryKey: ['workspaces-list'] });
      refreshMe();
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '创建工作区失败');
    } finally {
      setLoading(false);
    }
  };

  const submitEdit = async (e: FormEvent) => {
    e.preventDefault();
    if (!editWs) return;
    setModalError(''); setLoading(true);
    try {
      await apiRequest('/workspaces/' + editWs.id, { method: 'PATCH', body: { name: editName.trim(), code: editCode.trim() } });
      toast('success', '工作区信息已更新');
      setEditWs(null);
      qc.invalidateQueries({ queryKey: ['workspaces-list'] });
      refreshMe();
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '保存失败');
    } finally {
      setLoading(false);
    }
  };

  const toggleStatus = async () => {
    if (!statusTarget) return;
    setLoading(true);
    try {
      const next = statusTarget.status === 'active' ? 'disabled' : 'active';
      await apiRequest('/workspaces/' + statusTarget.id, { method: 'PATCH', body: { status: next } });
      toast('success', next === 'disabled' ? '工作区已停用：所有取号与审核将暂停，已有数据保留' : '工作区已恢复启用');
      setStatusTarget(null);
      qc.invalidateQueries({ queryKey: ['workspaces-list'] });
      refreshMe();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '状态更新失败');
    } finally {
      setLoading(false);
    }
  };

  const items = listQ.data || [];
  return (
    <div className="stack-16">
      <PageHeader title="全局工作区管理" subtitle="超级管理员可跨工作区创建、停用和配置任意机关工作区" actions={<Button variant="primary" onClick={() => { setCreateOpen(true); setModalError(''); }}><Plus size={16} className="mr-1" />新建工作区</Button>} />
      <Card>
        {listQ.isLoading ? <Spinner /> : items.length ? (
          <div className="overflow-x-auto">
            <table className="data-table">
              <thead><tr><th>工作区名称</th><th>编码</th><th>状态</th><th>我的成员身份</th><th>操作</th></tr></thead>
              <tbody>
                {items.map((w) => (
                  <tr key={w.id}>
                    <td className="font-medium text-slate-900">{w.name}</td>
                    <td className="font-mono text-xs text-slate-600">{w.code}</td>
                    <td><Badge tone={w.status === 'active' ? 'green' : 'red'}>{w.status === 'active' ? '运行中' : '已停用'}</Badge></td>
                    <td className="text-xs text-slate-500">{w.is_member ? (w.roles.length ? w.roles.join(', ') : '普通成员') : '非成员（超管跨区访问）'}</td>
                    <td>
                      <div className="flex items-center inline-6">
                        <Button size="sm" variant="ghost" onClick={() => { setEditWs(w); setEditName(w.name); setEditCode(w.code); setModalError(''); }}><Pencil size={13} className="mr-1" />编辑</Button>
                        <Button size="sm" variant={w.status === 'active' ? 'danger-soft' : 'secondary'} onClick={() => setStatusTarget(w)}>{w.status === 'active' ? '停用' : '启用'}</Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <EmptyState title="暂无工作区" />}
      </Card>

      <Modal open={createOpen} title="新建工作区" subtitle="创建工作区将自动初始化定时导出参数" onClose={() => setCreateOpen(false)} width={560}
        footer={<><Button onClick={() => setCreateOpen(false)} disabled={loading}>取消</Button><Button variant="primary" loading={loading} onClick={() => { document.getElementById('create-ws-submit')?.click(); }}>创建工作区</Button></>}>
        <form onSubmit={submitCreate} className="stack-14">
          <button id="create-ws-submit" type="submit" className="hidden" aria-hidden="true" tabIndex={-1} />
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <div className="grid-cards-2">
            <Field label="工作区名称" required><Input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 办公室公文科" required minLength={2} maxLength={64} /></Field>
            <Field label="唯一编码" required hint="2–32 位字母、数字、下划线或连字符">
              <Input value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} placeholder="如 BGS-GWK" required />
            </Field>
          </div>
          <Field label="指定初始工作区管理员（按住 Ctrl 可多选）" hint="可不选，稍后在工作区成员页添加；被选中用户会获得该工作区的 workspace_admin 角色">
            <select multiple size={6} className="input-base py-2" value={adminIds} onChange={(e) => setAdminIds((Array.prototype.slice.call(e.target.selectedOptions) as HTMLOptionElement[]).map((o) => o.value))}>
              {(usersQ.data?.items || []).map((u) => <option key={u.id} value={u.id}>{u.display_name}（@{u.username}）</option>)}
            </select>
          </Field>
        </form>
      </Modal>

      <Modal open={Boolean(editWs)} title="编辑工作区信息" onClose={() => setEditWs(null)} width={480}
        footer={<><Button onClick={() => setEditWs(null)} disabled={loading}>取消</Button><Button variant="primary" loading={loading} onClick={() => { document.getElementById('edit-ws-submit')?.click(); }}>保存</Button></>}>
        <form onSubmit={submitEdit} className="stack-12">
          <button id="edit-ws-submit" type="submit" className="hidden" aria-hidden="true" tabIndex={-1} />
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <Field label="工作区名称" required><Input value={editName} onChange={(e) => setEditName(e.target.value)} required /></Field>
          <Field label="唯一编码" required><Input value={editCode} onChange={(e) => setEditCode(e.target.value.toUpperCase())} required /></Field>
        </form>
      </Modal>

      <ConfirmModal open={Boolean(statusTarget)} title={statusTarget?.status === 'active' ? '停用工作区' : '启用工作区'}
        description={statusTarget ? '确认' + (statusTarget.status === 'active' ? '停用' : '启用') + '「' + statusTarget.name + '」吗？' : ''}
        confirmText="确认" danger={statusTarget?.status === 'active'} loading={loading} onClose={() => setStatusTarget(null)} onConfirm={toggleStatus} />
    </div>
  );
}

import { FormEvent, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, UserMinus } from 'lucide-react';
import { apiRequest, ApiError } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { MemberItem } from '../types';
import {
  AlertBox, Badge, Button, Card, ConfirmModal, EmptyState, Field, Input, Modal, PageHeader, Spinner, useToast,
} from '../components/ui';

function RolesCheckboxes({ roles, onChange }: { roles: string[]; onChange: (r: string[]) => void }) {
  const toggle = (role: string, checked: boolean) => {
    if (checked) onChange(roles.indexOf(role) >= 0 ? roles : roles.concat(role));
    else onChange(roles.filter((r) => r !== role));
  };
  return (
    <div className="stack-10">
      <label className="flex items-start cursor-pointer rounded-lg border border-slate-200 p-3 bg-white">
        <input type="checkbox" className="mt-0.5 mr-2.5 h-4 w-4" checked={roles.indexOf('workspace_admin') >= 0} onChange={(e) => toggle('workspace_admin', e.target.checked)} />
        <span>
          <span className="block text-sm font-medium text-slate-800">工作区管理员</span>
          <span className="block text-xs text-slate-500 mt-0.5">管理模板、成员、导出与审计。注意：只有管理员角色本身不能审核文号，审核必须另勾审核员。</span>
        </span>
      </label>
      <label className="flex items-start cursor-pointer rounded-lg border border-slate-200 p-3 bg-white">
        <input type="checkbox" className="mt-0.5 mr-2.5 h-4 w-4" checked={roles.indexOf('reviewer') >= 0} onChange={(e) => toggle('reviewer', e.target.checked)} />
        <span>
          <span className="block text-sm font-medium text-slate-800">审核员</span>
          <span className="block text-xs text-slate-500 mt-0.5">审核通过/驳回待审核申请，并可查看全部号码明细。仅审核员不能编辑模板。</span>
        </span>
      </label>
      <p className="text-xs text-slate-500 m-0">两项均不勾选时为普通成员：只能申请文号、查看自己的申请与本人待审核占用。</p>
    </div>
  );
}

export default function MembersPage() {
  const { currentWorkspaceId } = useAuth();
  const wsId = currentWorkspaceId;
  const qc = useQueryClient();
  const { toast } = useToast();
  const [addOpen, setAddOpen] = useState(false);
  const [identifierType, setIdentifierType] = useState<'username' | 'user_id'>('username');
  const [identifier, setIdentifier] = useState('');
  const [editMember, setEditMember] = useState<MemberItem | null>(null);
  const [roles, setRoles] = useState<string[]>([]);
  const [removeTarget, setRemoveTarget] = useState<MemberItem | null>(null);
  const [loading, setLoading] = useState(false);
  const [modalError, setModalError] = useState('');

  const q = useQuery({
    queryKey: ['workspace-members', wsId],
    queryFn: () => apiRequest<{ items: MemberItem[]; total: number }>('/workspaces/' + wsId + '/members'),
    enabled: Boolean(wsId),
  });

  const submitAdd = async (e: FormEvent) => {
    e.preventDefault();
    setModalError('');
    if (!identifier.trim()) {
      setModalError('请输入要加入成员的用户名或用户 ID');
      return;
    }
    setLoading(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/members', {
        method: 'POST',
        body: { [identifierType]: identifier.trim(), roles },
      });
      toast('success', '成员已加入当前工作区');
      setAddOpen(false);
      setIdentifier('');
      setRoles([]);
      qc.invalidateQueries();
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '添加成员失败');
    } finally {
      setLoading(false);
    }
  };

  const saveRoles = async () => {
    if (!editMember) return;
    setLoading(true);
    setModalError('');
    try {
      await apiRequest('/workspaces/' + wsId + '/members/' + editMember.user_id + '/roles', {
        method: 'PUT',
        body: { roles },
      });
      toast('success', '成员角色已更新，立即生效');
      setEditMember(null);
      qc.invalidateQueries();
    } catch (err) {
      setModalError(err instanceof ApiError ? err.message : '保存角色失败');
    } finally {
      setLoading(false);
    }
  };

  const removeMember = async () => {
    if (!removeTarget) return;
    setLoading(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/members/' + removeTarget.user_id, { method: 'DELETE' });
      toast('success', '成员已从工作区移除');
      setRemoveTarget(null);
      qc.invalidateQueries();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '移除成员失败');
      setRemoveTarget(null);
      qc.invalidateQueries();
    } finally {
      setLoading(false);
    }
  };

  const renderRoles = (m: MemberItem) => {
    if (!m.roles.length) return <Badge tone="slate">普通成员</Badge>;
    return (
      <div className="flex flex-wrap" style={{ marginBottom: -4 }}>
        {m.roles.map((r) => (
          <span key={r} className="mb-1 mr-1.5">
            <Badge tone={r === 'workspace_admin' ? 'blue' : 'green'}>{r === 'workspace_admin' ? '工作区管理员' : '审核员'}</Badge>
          </span>
        ))}
      </div>
    );
  };

  return (
    <div className="stack-16">
      <PageHeader
        title="成员与角色"
        subtitle="管理当前工作区的成员身份、管理员角色和审核员角色"
        actions={<Button variant="primary" onClick={() => { setAddOpen(true); setModalError(''); }}><Plus size={16} className="mr-1" />添加成员</Button>}
      />
      <AlertBox kind="info">
        安全约束：成员仍有「待审核（pending）」申请时不能移除出工作区；超管角色属于全局平台权限，请在超管后台管理。
      </AlertBox>
      <Card>
        {q.isLoading ? <Spinner /> : q.data?.items.length ? (
          <div className="overflow-x-auto">
            <table className="data-table">
              <thead><tr><th>成员姓名</th><th>登录用户名</th><th>账号状态</th><th>工作区角色</th><th>用户 ID</th><th>操作</th></tr></thead>
              <tbody>
                {q.data.items.map((m) => (
                  <tr key={m.user_id}>
                    <td className="font-medium text-slate-900">{m.display_name}</td>
                    <td>{m.username}</td>
                    <td>{m.status === 'active' ? <Badge tone="green">正常</Badge> : <Badge tone="red">已停用</Badge>}</td>
                    <td>{renderRoles(m)}</td>
                    <td className="font-mono text-[11px] text-slate-400">{m.user_id.slice(0, 8)}…</td>
                    <td>
                      <div className="flex items-center inline-6">
                        <Button size="sm" variant="ghost" onClick={() => { setEditMember(m); setRoles(m.roles.slice()); setModalError(''); }}><Pencil size={13} className="mr-1" />角色</Button>
                        <Button size="sm" variant="danger-soft" onClick={() => setRemoveTarget(m)}><UserMinus size={13} className="mr-1" />移除</Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <EmptyState title="当前工作区还没有成员" />}
      </Card>

      <Modal open={addOpen} title="添加工作区成员" subtitle="用户需先由超级管理员在全局账号中创建" onClose={() => setAddOpen(false)} width={540}
        footer={
          <>
            <Button onClick={() => setAddOpen(false)} disabled={loading}>取消</Button>
            <Button variant="primary" loading={loading} onClick={() => { document.getElementById('add-member-submit')?.click(); }}>确认添加</Button>
          </>
        }>
        <form onSubmit={submitAdd} className="stack-14">
          <button id="add-member-submit" type="submit" className="hidden" aria-hidden="true" tabIndex={-1} />
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <Field label="按用户名或用户 ID 查找" required>
            <div className="flex items-center inline-8">
              <select className="select-base w-32 shrink-0" value={identifierType} onChange={(e) => setIdentifierType(e.target.value as 'username' | 'user_id')}>
                <option value="username">登录用户名</option>
                <option value="user_id">用户 ID</option>
              </select>
              <Input value={identifier} onChange={(e) => setIdentifier(e.target.value)} placeholder={identifierType === 'username' ? '如 zhangsan' : '输入完整用户 UUID'} required />
            </div>
          </Field>
          <div>
            <div className="text-sm font-medium text-slate-700 mb-2">分配角色（可多选）</div>
            <RolesCheckboxes roles={roles} onChange={setRoles} />
          </div>
        </form>
      </Modal>

      <Modal open={Boolean(editMember)} title="编辑成员角色" subtitle={editMember ? editMember.display_name + '（' + editMember.username + '）' : ''} onClose={() => setEditMember(null)} width={540}
        footer={
          <>
            <Button onClick={() => setEditMember(null)} disabled={loading}>取消</Button>
            <Button variant="primary" loading={loading} onClick={saveRoles}>保存角色</Button>
          </>
        }>
        <div className="stack-12">
          {modalError && <AlertBox kind="error">{modalError}</AlertBox>}
          <RolesCheckboxes roles={roles} onChange={setRoles} />
        </div>
      </Modal>

      <ConfirmModal
        open={Boolean(removeTarget)}
        title="移除工作区成员"
        description={removeTarget ? '确认将「' + removeTarget.display_name + '」移出当前工作区吗？历史已分配文号与申请记录会保留，但其本人待审核申请会导致移除被拦截。' : ''}
        confirmText="确认移除"
        danger
        loading={loading}
        onClose={() => setRemoveTarget(null)}
        onConfirm={removeMember}
      />
    </div>
  );
}

import { FormEvent, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Search } from 'lucide-react';
import { apiRequest, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { AuditItem, Paged } from '../types';
import { Badge, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Pagination, Select, Spinner } from '../components/ui';

function renderJson(value: unknown): string {
  if (value === null || value === undefined || value === '') return '（空）';
  if (typeof value === 'string') {
    try { return JSON.stringify(JSON.parse(value), null, 2); } catch { return value; }
  }
  try { return JSON.stringify(value, null, 2); } catch { return String(value); }
}

const auditActions: Array<{ value: string; label: string }> = [
  { value: 'application_created', label: '提交取号申请' },
  { value: 'application_approved', label: '审核通过' },
  { value: 'application_rejected', label: '审核驳回（回池）' },
  { value: 'application_cancelled', label: '取消申请（回池）' },
  { value: 'application_voided', label: '作废已分配文号' },
  { value: 'number_blocked_display_conflict', label: '号码展示冲突屏蔽' },
  { value: 'cross_template_collision_blocked', label: '跨模板碰撞安全屏蔽' },
  { value: 'template_created', label: '创建模板' },
  { value: 'template_updated', label: '更新模板' },
  { value: 'template_cloned', label: '克隆模板' },
  { value: 'template_enabled', label: '启用模板' },
  { value: 'template_disabled', label: '停用模板' },
  { value: 'member_added', label: '添加成员' },
  { value: 'member_roles_updated', label: '调整成员角色' },
  { value: 'member_removed', label: '移除成员' },
  { value: 'export_enqueued', label: '导出任务入队' },
  { value: 'export_settings_updated', label: '修改导出设置' },
  { value: 'workspace_created', label: '创建工作区' },
  { value: 'workspace_updated', label: '更新工作区' },
  { value: 'user_created', label: '创建用户账号' },
  { value: 'user_updated', label: '更新用户账号' },
  { value: 'user_password_reset', label: '重置用户密码' },
  { value: 'password_changed', label: '修改本人密码' },
  { value: 'super_admin_granted', label: '授予超级管理员' },
  { value: 'super_admin_revoked', label: '撤销超级管理员' },
  { value: 'builtin_admin_seeded', label: '创建内置管理员' },
  { value: 'builtin_admin_reset', label: '重置内置管理员密码' },
  { value: 'test_data_generated', label: '生成测试数据' },
];

export default function AuditLogsPage({ globalMode = false }: { globalMode?: boolean }) {
  const { currentWorkspaceId, workspaces } = useAuth();
  const [actionInput, setActionInput] = useState('');
  const [fromInput, setFromInput] = useState('');
  const [toInput, setToInput] = useState('');
  const [wsFilter, setWsFilter] = useState('');
  const [applied, setApplied] = useState({ action: '', from: '', to: '', ws: '' });
  const [page, setPage] = useState(1);
  const [detail, setDetail] = useState<AuditItem | null>(null);

  const effectiveWs = globalMode ? applied.ws : currentWorkspaceId;
  const q = useQuery({
    queryKey: ['audit-logs', globalMode, effectiveWs, applied.action, applied.from, applied.to, page],
    queryFn: () => {
      const p = new URLSearchParams({ page: String(page), page_size: '20' });
      if (applied.action) p.set('action', applied.action);
      if (applied.from) p.set('date_from', applied.from);
      if (applied.to) p.set('date_to', applied.to);
      const base = globalMode ? '/admin/audit-logs' : '/workspaces/' + effectiveWs + '/audit-logs';
      if (globalMode && applied.ws) p.set('workspace_id', applied.ws);
      return apiRequest<Paged<AuditItem>>(base + '?' + p.toString());
    },
    enabled: globalMode || Boolean(effectiveWs),
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setApplied({ action: actionInput.trim(), from: fromInput, to: toInput, ws: wsFilter });
    setPage(1);
  };

  const actionLabel = (a: string) => {
    const found = auditActions.find((x) => x.value === a);
    return found ? found.label : a;
  };

  return (
    <div className="stack-16">
      <PageHeader title={globalMode ? '全局审计日志' : '工作区审计日志'} subtitle="审计日志只增不改不删，完整记录操作人、对象、前后快照与请求链路 ID" />

      <Card>
        <form onSubmit={submit} className="px-4 pt-3 pb-1 border-b border-slate-200 flex flex-wrap items-end">
          <div className="mr-2.5 mb-2" style={{ width: 210 }}>
            <Field label="动作">
              <Select value={actionInput} onChange={(e) => setActionInput(e.target.value)}>
                <option value="">全部动作</option>
                {auditActions.map((a) => <option key={a.value} value={a.value}>{a.label}</option>)}
              </Select>
            </Field>
          </div>
          <div className="mr-2.5 mb-2" style={{ width: 156 }}><Field label="开始日期"><Input type="date" value={fromInput} onChange={(e) => setFromInput(e.target.value)} /></Field></div>
          <div className="mr-2.5 mb-2" style={{ width: 156 }}><Field label="结束日期"><Input type="date" value={toInput} onChange={(e) => setToInput(e.target.value)} /></Field></div>
          {globalMode && (
            <div className="mr-2.5 mb-2" style={{ width: 220 }}>
              <Field label="所属工作区">
                <Select value={wsFilter} onChange={(e) => setWsFilter(e.target.value)}>
                  <option value="">全部工作区</option>
                  {workspaces.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
                </Select>
              </Field>
            </div>
          )}
          <Button type="submit" variant="primary" className="mr-2 mb-2"><Search size={15} className="mr-1.5" />查询</Button>
          <Button type="button" className="mb-2" onClick={() => { setActionInput(''); setFromInput(''); setToInput(''); setWsFilter(''); setApplied({ action: '', from: '', to: '', ws: '' }); setPage(1); }}>重置</Button>
        </form>

        {q.isLoading ? <Spinner /> : q.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead><tr><th>时间</th><th>操作人</th>{globalMode && <th>工作区</th>}<th>动作</th><th>对象 / 原因</th><th>操作</th></tr></thead>
                <tbody>
                  {q.data.items.map((it) => (
                    <tr key={it.id}>
                      <td className="text-xs text-slate-600 whitespace-nowrap">{formatDateTime(it.created_at)}</td>
                      <td>
                        <div className="font-medium text-slate-800 text-xs">{it.actor_name}</div>
                        {it.actor_username && <div className="text-[11px] text-slate-400">@{it.actor_username}</div>}
                      </td>
                      {globalMode && <td className="text-xs text-slate-600">{it.workspace_name || <Badge tone="slate">全局</Badge>}</td>}
                      <td><Badge tone={it.action.indexOf('void') >= 0 || it.action.indexOf('collision') >= 0 ? 'red' : 'blue'}>{actionLabel(it.action)}</Badge><div className="text-[10px] text-slate-400 mt-1">{it.action}</div></td>
                      <td className="text-xs max-w-xs">
                        <div className="text-slate-600 truncate" title={it.target_id}>{it.target_type} · <span className="font-mono">{it.target_id ? it.target_id.slice(0, 12) : '—'}</span></div>
                        {it.reason && <div className="text-amber-800 mt-0.5 truncate" title={it.reason}>{it.reason}</div>}
                      </td>
                      <td><Button size="sm" variant="ghost" onClick={() => setDetail(it)}>查看详情</Button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={20} total={q.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="没有匹配的审计记录" />}
      </Card>

      <Modal open={Boolean(detail)} title="审计事件详情" subtitle={detail ? formatDateTime(detail.created_at) + ' · ' + detail.action : ''} onClose={() => setDetail(null)} width={760}
        footer={<Button onClick={() => setDetail(null)}>关闭</Button>}>
        {detail && (
          <div className="stack-12 text-xs">
            <div className="grid-cards-2">
              <div><span className="text-slate-500">操作人：</span>{detail.actor_name} {detail.actor_username && '(' + detail.actor_username + ')'}</div>
              <div><span className="text-slate-500">工作区：</span>{detail.workspace_name || detail.workspace_id || '全局'}</div>
              <div><span className="text-slate-500">来源 IP：</span>{detail.ip || '—'}</div>
              <div><span className="text-slate-500">请求 ID：</span><span className="font-mono">{detail.request_id || '—'}</span></div>
            </div>
            {detail.reason && <div className="rounded bg-amber-50 p-2.5 text-amber-900"><strong>原因/备注：</strong>{detail.reason}</div>}
            <div>
              <div className="font-semibold text-slate-700 mb-1">变更前快照</div>
              <pre className="code-box m-0 max-h-52 overflow-auto">{renderJson(detail.before)}</pre>
            </div>
            <div>
              <div className="font-semibold text-slate-700 mb-1">变更后快照</div>
              <pre className="code-box m-0 max-h-52 overflow-auto">{renderJson(detail.after)}</pre>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}

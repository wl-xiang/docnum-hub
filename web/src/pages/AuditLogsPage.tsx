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

const actionSuggestions = [
  'application_create', 'application_cancel', 'application_approve', 'application_reject', 'application_void',
  'template_create', 'template_update', 'template_clone', 'template_disable', 'template_enable',
  'member_add', 'member_roles_update', 'member_remove', 'export_settings_update', 'export_trigger',
  'user_created', 'password_reset', 'super_admin_granted', 'super_admin_revoked', 'workspace_created',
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
    const map: Record<string, string> = {
      application_create: '提交取号申请', application_cancel: '取消申请（回池）', application_approve: '审核通过',
      application_reject: '审核驳回（回池）', application_void: '作废已分配文号', template_create: '创建模板',
      template_update: '更新模板', template_clone: '克隆模板', template_disable: '停用模板', template_enable: '启用模板',
      member_add: '添加成员', member_roles_update: '调整成员角色', member_remove: '移除成员',
      export_settings_update: '修改导出设置', export_trigger: '触发手动导出', user_created: '创建用户账号',
      password_reset: '重置密码', super_admin_granted: '授予超级管理员', super_admin_revoked: '撤销超级管理员',
      workspace_created: '创建工作区', cross_template_collision_blocked: '跨模板碰撞安全屏蔽',
    };
    return map[a] || a;
  };

  return (
    <div className="stack-16">
      <PageHeader title={globalMode ? '全局审计日志' : '工作区审计日志'} subtitle="审计日志只增不改不删，完整记录操作人、对象、前后快照与请求链路 ID" />

      <Card>
        <form onSubmit={submit} className="p-4 border-b border-slate-200 flex flex-wrap items-end stack-10" style={{ marginRight: -12 }}>
          <div className="mr-3" style={{ width: 200 }}>
            <Field label="动作代码">
              <Input value={actionInput} onChange={(e) => setActionInput(e.target.value)} list="audit-actions" placeholder="如 application_approve" />
            </Field>
          </div>
          <datalist id="audit-actions">{actionSuggestions.map((a) => <option key={a} value={a}>{a}</option>)}</datalist>
          <div className="mr-3" style={{ width: 160 }}><Field label="开始日期"><Input type="date" value={fromInput} onChange={(e) => setFromInput(e.target.value)} /></Field></div>
          <div className="mr-3" style={{ width: 160 }}><Field label="结束日期"><Input type="date" value={toInput} onChange={(e) => setToInput(e.target.value)} /></Field></div>
          {globalMode && (
            <div className="mr-3" style={{ width: 220 }}>
              <Field label="所属工作区">
                <Select value={wsFilter} onChange={(e) => setWsFilter(e.target.value)}>
                  <option value="">全部工作区</option>
                  {workspaces.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
                </Select>
              </Field>
            </div>
          )}
          <Button type="submit" variant="primary"><Search size={15} className="mr-1.5" />查询</Button>
          <Button type="button" onClick={() => { setActionInput(''); setFromInput(''); setToInput(''); setWsFilter(''); setApplied({ action: '', from: '', to: '', ws: '' }); setPage(1); }}>重置</Button>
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

import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiRequest, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { NumberItem, NumberSummary, TemplateItem } from '../types';
import { AlertBox, Card, CopyButton, EmptyState, PageHeader, Pagination, Select, Spinner, StatusBadge } from '../components/ui';

interface NumbersResponse {
  items: NumberItem[];
  summary: NumberSummary;
  scope: string;
  page: number;
  page_size: number;
  total: number;
}

export default function NumbersPoolPage() {
  const { currentWorkspaceId } = useAuth();
  const wsId = currentWorkspaceId;
  const [status, setStatus] = useState('');
  const [templateId, setTemplateId] = useState('');
  const [page, setPage] = useState(1);

  const q = useQuery({
    queryKey: ['numbers', wsId, status, templateId, page],
    queryFn: () => {
      const p = new URLSearchParams({ page: String(page), page_size: '15' });
      if (status) p.set('status', status);
      if (templateId) p.set('template_id', templateId);
      return apiRequest<NumbersResponse>('/workspaces/' + wsId + '/numbers?' + p.toString());
    },
    enabled: Boolean(wsId),
  });
  const templatesQ = useQuery({
    queryKey: ['templates-all', wsId],
    queryFn: () => apiRequest<{ items: TemplateItem[] }>('/workspaces/' + wsId + '/templates'),
    enabled: Boolean(wsId),
  });

  const summary = q.data?.summary;
  const isFull = q.data?.scope === 'full';

  return (
    <div className="stack-16">
      <PageHeader title="号码池" subtitle="查看号码状态汇总与占用情况；作废与安全屏蔽号码永不回池" />
      <div className="stat-grid">
        <Card className="p-4"><div className="text-xs text-slate-500">回池可用</div><div className="text-2xl font-semibold text-green-700 mt-1">{summary ? summary.available : '—'}</div></Card>
        <Card className="p-4"><div className="text-xs text-slate-500">待审核占用</div><div className="text-2xl font-semibold text-amber-700 mt-1">{summary ? summary.reserved : '—'}</div></Card>
        <Card className="p-4"><div className="text-xs text-slate-500">已正式分配</div><div className="text-2xl font-semibold text-blue-700 mt-1">{summary ? summary.allocated : '—'}</div></Card>
        <Card className="p-4"><div className="text-xs text-slate-500">已作废（不回池）</div><div className="text-2xl font-semibold text-rose-700 mt-1">{summary ? summary.voided : '—'}</div></Card>
      </div>

      {q.data && !isFull && (
        <AlertBox kind="info">当前角色仅显示「本人待审核占用」的号码明细；可查看上方号码池整体汇总。非本人明细仅向审核员、工作区管理员或超级管理员开放。</AlertBox>
      )}
      {summary && summary.blocked > 0 && isFull && (
        <AlertBox kind="info">安全提示：号码池中有 {summary.blocked} 个号码因跨模板显示格式碰撞被系统安全屏蔽（blocked），不会分配且不会回池，详情可联系管理员核查审计日志。</AlertBox>
      )}

      <Card>
        <div className="p-4 border-b border-slate-200 flex items-center inline-10 flex-wrap">
          <Select className="w-48" value={templateId} onChange={(e) => { setTemplateId(e.target.value); setPage(1); }} aria-label="按模板筛选">
            <option value="">全部模板</option>
            {(templatesQ.data?.items || []).map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
          </Select>
          {isFull && (
            <Select className="w-40" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }} aria-label="按号码状态筛选">
              <option value="">全部状态</option>
              <option value="available">回池可用</option>
              <option value="reserved">待审核占用</option>
              <option value="allocated">已正式分配</option>
              <option value="voided">已作废</option>
              <option value="blocked">安全屏蔽</option>
            </Select>
          )}
        </div>
        {q.isLoading ? <Spinner /> : q.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead>
                  {isFull ? (
                    <tr><th>文号/序号</th><th>模板</th><th>状态</th><th>占有人</th><th>分配/占用时间</th><th>操作</th></tr>
                  ) : (
                    <tr><th>本人待审核文号</th><th>模板</th><th>状态</th><th>生成时间</th><th>操作</th></tr>
                  )}
                </thead>
                <tbody>
                  {q.data.items.map((it) => (
                    <tr key={it.id}>
                      <td className="font-medium text-slate-900">{it.display_snapshot || ('数值 ' + it.number)}</td>
                      <td className="text-xs text-slate-600">{it.template_name}</td>
                      <td><StatusBadge status={it.status} /></td>
                      {isFull ? (
                        <>
                          <td className="text-xs text-slate-600">{it.reserved_by_name || '—'}</td>
                          <td className="text-xs text-slate-500">{formatDateTime(it.allocated_at || it.created_at)}</td>
                        </>
                      ) : (
                        <td className="text-xs text-slate-500">{formatDateTime(it.created_at)}</td>
                      )}
                      <td>{it.display_snapshot && <CopyButton text={it.display_snapshot} />}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={15} total={q.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="暂无号码记录" description={isFull ? '取消回池或历史分配记录生成后会显示在这里' : '你当前没有待审核占用的号码'} />}
      </Card>
    </div>
  );
}

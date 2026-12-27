import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, ApiError, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { ApplicationItem, Paged } from '../types';
import {
  Button, Card, ConfirmModal, CopyButton, EmptyState, Input, Modal, PageHeader,
  Pagination, Select, Spinner, StatusBadge, useToast,
} from '../components/ui';

export default function MyApplicationsPage() {
  const { currentWorkspaceId, currentWorkspace } = useAuth();
  const wsId = currentWorkspaceId;
  const qc = useQueryClient();
  const { toast } = useToast();
  const [status, setStatus] = useState('');
  const [keyword, setKeyword] = useState('');
  const [keywordInput, setKeywordInput] = useState('');
  const [page, setPage] = useState(1);
  const [detail, setDetail] = useState<ApplicationItem | null>(null);
  const [cancelTarget, setCancelTarget] = useState<ApplicationItem | null>(null);
  const [acting, setActing] = useState(false);

  const query = new URLSearchParams({ mine: '1', page: String(page), page_size: '15' });
  if (status) query.set('status', status);
  if (keyword) query.set('q', keyword);
  const listQ = useQuery({
    queryKey: ['my-applications', wsId, status, keyword, page],
    queryFn: () => apiRequest<Paged<ApplicationItem>>('/workspaces/' + wsId + '/applications?' + query.toString()),
    enabled: Boolean(wsId && currentWorkspace?.is_member),
  });

  const cancelApply = async () => {
    if (!cancelTarget) return;
    setActing(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/applications/' + cancelTarget.id + '/cancel', { method: 'POST', body: {} });
      toast('success', '申请已取消，对应号码已安全回池');
      setCancelTarget(null);
      qc.invalidateQueries();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '取消失败');
      if (err instanceof ApiError && err.status === 409) {
        setCancelTarget(null);
        qc.invalidateQueries();
      }
    } finally {
      setActing(false);
    }
  };

  return (
    <div className="stack-16">
      <PageHeader title="我的申请" subtitle="查看本人申请的全部状态流转记录；待审核申请可随时取消并释放号码" />
      <Card>
        <div className="p-4 border-b border-slate-200 flex flex-wrap items-center justify-between wrap-spaced">
          <div className="flex items-center inline-8">
            <Select className="w-36" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }} aria-label="状态筛选">
              <option value="">全部状态</option>
              <option value="pending">待审核</option>
              <option value="approved">已通过</option>
              <option value="rejected">已驳回</option>
              <option value="cancelled">已取消</option>
              <option value="voided">已作废</option>
            </Select>
            <Input
              className="w-64"
              placeholder="搜索文号或模板名称，回车搜索"
              value={keywordInput}
              onChange={(e) => setKeywordInput(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter') { setKeyword(keywordInput.trim()); setPage(1); } }}
            />
            <Button onClick={() => { setKeyword(keywordInput.trim()); setPage(1); }}>查询</Button>
          </div>
          <span className="text-xs text-slate-500">仅显示当前账号提交的申请</span>
        </div>
        {listQ.isLoading ? <Spinner /> : listQ.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead>
                  <tr><th>文号</th><th>模板</th><th>状态</th><th>申请时间</th><th>审核意见</th><th>操作</th></tr>
                </thead>
                <tbody>
                  {listQ.data.items.map((app) => (
                    <tr key={app.id}>
                      <td>
                        <div className="font-medium text-slate-900">{app.display_snapshot}</div>
                        <div className="text-[11px] text-slate-400">序号 {app.number}</div>
                      </td>
                      <td className="text-xs text-slate-600">{app.template_name_snapshot}</td>
                      <td><StatusBadge status={app.status} /></td>
                      <td className="text-xs text-slate-500">{formatDateTime(app.created_at)}</td>
                      <td className="max-w-[220px] truncate text-xs text-slate-600" title={app.status === 'voided' ? app.void_reason : app.review_comment}>
                        {app.status === 'voided' ? '作废：' + app.void_reason : (app.review_comment || '—')}
                      </td>
                      <td>
                        <div className="flex items-center inline-4">
                          <Button variant="ghost" size="sm" onClick={() => setDetail(app)}>详情</Button>
                          <CopyButton text={app.display_snapshot} />
                          {app.status === 'pending' && (
                            <Button variant="danger-soft" size="sm" onClick={() => setCancelTarget(app)}>取消</Button>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={15} total={listQ.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="没有符合条件的申请" description="调整筛选条件或前往申请文号" />}
      </Card>

      <Modal open={Boolean(detail)} title="申请详情" onClose={() => setDetail(null)} width={640}
        footer={<Button onClick={() => setDetail(null)}>关闭</Button>}>
        {detail && (
          <div className="stack-14 text-sm">
            <div className="rounded-lg bg-slate-50 p-4 flex items-center justify-between">
              <span className="text-lg font-semibold text-slate-900">{detail.display_snapshot}</span>
              <StatusBadge status={detail.status} />
            </div>
            <div className="grid-cards-2 text-xs gap-2">
              <div><span className="text-slate-500">模板名称：</span>{detail.template_name_snapshot}</div>
              <div><span className="text-slate-500">模板年份：</span>{detail.template_year}</div>
              <div><span className="text-slate-500">数值序号：</span>{detail.number}</div>
              <div><span className="text-slate-500">申请人：</span>{detail.applicant_name}</div>
              <div><span className="text-slate-500">申请时间：</span>{formatDateTime(detail.created_at)}</div>
              <div><span className="text-slate-500">审核时间：</span>{formatDateTime(detail.reviewed_at)}</div>
              <div><span className="text-slate-500">审核人：</span>{detail.reviewer_name || '—'}</div>
              <div><span className="text-slate-500">审核意见：</span>{detail.review_comment || '—'}</div>
              {detail.status === 'cancelled' && <div><span className="text-slate-500">取消时间：</span>{formatDateTime(detail.cancelled_at)}</div>}
              {detail.status === 'voided' && (
                <>
                  <div><span className="text-slate-500">作废人：</span>{detail.voider_name}</div>
                  <div><span className="text-slate-500">作废时间：</span>{formatDateTime(detail.voided_at)}</div>
                  <div className="col-span-2"><span className="text-slate-500">作废原因：</span>{detail.void_reason}</div>
                </>
              )}
            </div>
            <p className="text-xs text-slate-500 m-0">说明：申请记录永久保留提交时的文号快照，后续模板修改不影响历史记录。</p>
          </div>
        )}
      </Modal>

      <ConfirmModal
        open={Boolean(cancelTarget)}
        title="取消待审核申请"
        description={cancelTarget ? '确认取消文号「' + cancelTarget.display_snapshot + '」的申请吗？取消后该号码将回到号码池并可分配给他人，本操作会记入审计。' : ''}
        confirmText="确认取消申请"
        danger
        loading={acting}
        onClose={() => setCancelTarget(null)}
        onConfirm={cancelApply}
      />
    </div>
  );
}

import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, ApiError, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { ApplicationItem, Paged } from '../types';
import {
  AlertBox, Button, Card, ConfirmModal, CopyButton, EmptyState, Field, Modal, PageHeader,
  Pagination, Select, Spinner, StatusBadge, Textarea, useToast,
} from '../components/ui';

export default function ReviewQueuePage() {
  const { currentWorkspaceId, currentWorkspace, user } = useAuth();
  const wsId = currentWorkspaceId;
  const canReview = Boolean(currentWorkspace?.can_review);
  const isSuper = Boolean(user?.is_super_admin);
  const { toast } = useToast();
  const qc = useQueryClient();
  const [status, setStatus] = useState('pending');
  const [page, setPage] = useState(1);
  const [reviewModal, setReviewModal] = useState<{ action: 'approve' | 'reject'; item: ApplicationItem } | null>(null);
  const [comment, setComment] = useState('');
  const [commentError, setCommentError] = useState('');
  const [voidTarget, setVoidTarget] = useState<ApplicationItem | null>(null);
  const [acting, setActing] = useState(false);

  const listQ = useQuery({
    queryKey: ['review-queue', wsId, status, page],
    queryFn: () => apiRequest<Paged<ApplicationItem>>('/workspaces/' + wsId + '/applications?status=' + status + '&page=' + page + '&page_size=15'),
    enabled: Boolean(wsId && (canReview || isSuper)),
  });

  if (!canReview && !isSuper) {
    return (
      <div>
        <PageHeader title="审核队列" subtitle="审核操作需要审核员角色" />
        <AlertBox kind="info">你当前没有审核权限。如需审核文号，请联系工作区管理员为你分配「审核员」角色。</AlertBox>
      </div>
    );
  }

  const submitReview = async () => {
    if (!reviewModal) return;
    const text = comment.trim();
    if (reviewModal.action === 'reject' && !text) {
      setCommentError('驳回意见不能为空，请说明驳回原因');
      return;
    }
    setActing(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/applications/' + reviewModal.item.id + '/' + reviewModal.action, {
        method: 'POST',
        body: { comment: text },
      });
      toast('success', reviewModal.action === 'approve' ? '已通过申请，文号正式分配' : '已驳回申请，号码已安全回池');
      setReviewModal(null);
      qc.invalidateQueries();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '操作失败');
      if (err instanceof ApiError && err.status === 409) {
        setReviewModal(null);
        qc.invalidateQueries();
      }
    } finally {
      setActing(false);
    }
  };

  const doVoid = async (reason: string) => {
    if (!voidTarget) return;
    setActing(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/applications/' + voidTarget.id + '/void', {
        method: 'POST',
        body: { reason },
      });
      toast('success', '文号已作废；该号码永久占位不会回池');
      setVoidTarget(null);
      qc.invalidateQueries();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '作废失败');
      if (err instanceof ApiError && err.status === 409) setVoidTarget(null);
      qc.invalidateQueries();
    } finally {
      setActing(false);
    }
  };

  return (
    <div className="stack-16">
      <PageHeader
        title="审核队列"
        subtitle={canReview ? '你具备当前工作区的审核员权限，可以处理待审核申请' : '超级管理员跨工作区管理视图：审核通过仍需成员+审核员角色，你可以执行作废操作'}
      />
      <Card>
        <div className="p-4 border-b border-slate-200 flex flex-wrap items-center justify-between">
          <div className="flex items-center inline-8">
            <Select className="w-40" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }} aria-label="申请状态">
              <option value="pending">待审核</option>
              <option value="approved">已通过</option>
              <option value="rejected">已驳回</option>
              <option value="cancelled">已取消</option>
              <option value="voided">已作废</option>
            </Select>
            <Button size="sm" onClick={() => qc.invalidateQueries()}>刷新列表</Button>
          </div>
          <span className="text-xs text-slate-500">并发冲突时会提示刷新，不会产生重复审核</span>
        </div>
        {listQ.isLoading ? <Spinner /> : listQ.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead>
                  <tr><th>文号</th><th>申请人</th><th>模板</th><th>状态</th><th>申请时间</th><th>操作</th></tr>
                </thead>
                <tbody>
                  {listQ.data.items.map((app) => (
                    <tr key={app.id}>
                      <td>
                        <div className="font-medium text-slate-900">{app.display_snapshot}</div>
                        <div className="text-[11px] text-slate-400">序号 {app.number}</div>
                      </td>
                      <td className="text-sm">{app.applicant_name}</td>
                      <td className="text-xs text-slate-600">{app.template_name_snapshot}</td>
                      <td><StatusBadge status={app.status} /></td>
                      <td className="text-xs text-slate-500">{formatDateTime(app.created_at)}</td>
                      <td>
                        <div className="flex items-center inline-6">
                          <CopyButton text={app.display_snapshot} label="复制" />
                          {app.status === 'pending' && canReview && (
                            <>
                              <Button size="sm" variant="primary" onClick={() => { setReviewModal({ action: 'approve', item: app }); setComment(''); setCommentError(''); }}>通过</Button>
                              <Button size="sm" variant="danger-soft" onClick={() => { setReviewModal({ action: 'reject', item: app }); setComment(''); setCommentError(''); }}>驳回</Button>
                            </>
                          )}
                          {app.status === 'approved' && isSuper && (
                            <Button size="sm" variant="danger-soft" onClick={() => setVoidTarget(app)}>作废</Button>
                          )}
                        </div>
                        {app.status === 'rejected' && app.review_comment && <div className="mt-1 text-xs text-red-600">原因：{app.review_comment}</div>}
                        {app.status === 'voided' && app.void_reason && <div className="mt-1 text-xs text-rose-700">作废原因：{app.void_reason}</div>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={15} total={listQ.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="当前状态下没有申请记录" />}
      </Card>

      <Modal
        open={Boolean(reviewModal)}
        title={reviewModal?.action === 'approve' ? '审核通过确认' : '驳回申请确认'}
        onClose={() => setReviewModal(null)}
        width={540}
        footer={
          <>
            <Button onClick={() => setReviewModal(null)} disabled={acting}>取消</Button>
            <Button variant={reviewModal?.action === 'approve' ? 'primary' : 'danger'} loading={acting} onClick={submitReview}>
              {reviewModal?.action === 'approve' ? '确认通过' : '确认驳回'}
            </Button>
          </>
        }
      >
        {reviewModal && (
          <div className="stack-12">
            <AlertBox kind={reviewModal.action === 'approve' ? 'info' : 'error'}>
              {reviewModal.action === 'approve'
                ? '通过后文号将正式分配给申请人，后续如需收回只能由超级管理员作废且号码不回池。'
                : '驳回后申请立即失效，占用的号码将释放回号码池供再次分配。'}
            </AlertBox>
            <div className="rounded-lg bg-slate-50 p-3">
              <div className="font-semibold text-slate-900">{reviewModal.item.display_snapshot}</div>
              <div className="text-xs text-slate-500 mt-1">申请人：{reviewModal.item.applicant_name} · 模板：{reviewModal.item.template_name_snapshot}</div>
            </div>
            <Field label="审核意见" required={reviewModal.action === 'reject'} error={commentError} hint="审核意见将展示给申请人并记录在审计日志中">
              <Textarea
                rows={3}
                value={comment}
                onChange={(e) => { setComment(e.target.value); setCommentError(''); }}
                placeholder={reviewModal.action === 'reject' ? '必填：请填写具体驳回原因' : '选填：可填写审核备注（默认“同意”）'}
                maxLength={500}
              />
            </Field>
          </div>
        )}
      </Modal>

      <ConfirmModal
        open={Boolean(voidTarget)}
        title="作废已分配文号"
        description={voidTarget ? '确认作废文号「' + voidTarget.display_snapshot + '」吗？作废后该号码永久保留 voided 占位，绝不回池复用。' : ''}
        confirmText="确认作废"
        requireReason
        reasonLabel="作废原因"
        reasonPlaceholder="请填写作废依据或原因（必填，不超过 500 字）"
        danger
        loading={acting}
        onClose={() => setVoidTarget(null)}
        onConfirm={doVoid}
      />
    </div>
  );
}

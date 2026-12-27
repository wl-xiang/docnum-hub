import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CopyPlus, Eye, Lock, Pencil, Plus } from 'lucide-react';
import { apiRequest, ApiError, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { TemplateItem } from '../types';
import { CloneTemplateModal } from '../components/CloneTemplateModal';
import { TemplateBlocksVisual } from '../components/TemplateBlocksVisual';
import {
  Badge, Button, Card, ConfirmModal, EmptyState, Modal, PageHeader, Spinner, StatusBadge, useToast,
} from '../components/ui';

export default function TemplatesPage() {
  const { currentWorkspaceId, currentWorkspace, user } = useAuth();
  const wsId = currentWorkspaceId;
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = Boolean(currentWorkspace?.can_manage || user?.is_super_admin);
  const isFullViewer = canManage || Boolean(((currentWorkspace?.roles || []).indexOf('reviewer') >= 0));
  const [statusFilter, setStatusFilter] = useState('');
  const [detail, setDetail] = useState<TemplateItem | null>(null);
  const [cloneTarget, setCloneTarget] = useState<TemplateItem | null>(null);
  const [statusTarget, setStatusTarget] = useState<TemplateItem | null>(null);
  const [acting, setActing] = useState(false);

  const q = useQuery({
    queryKey: ['templates-manage-list', wsId, statusFilter],
    queryFn: () => apiRequest<{ items: TemplateItem[]; can_manage: boolean }>('/workspaces/' + wsId + '/templates' + (statusFilter ? '?status=' + statusFilter : '')),
    enabled: Boolean(wsId),
  });

  const toggleStatus = async () => {
    if (!statusTarget) return;
    const nextDisabled = statusTarget.status === 'active';
    setActing(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/templates/' + statusTarget.id + (nextDisabled ? '/disable' : '/enable'), { method: 'POST', body: {} });
      toast('success', nextDisabled ? '模板已停用：不再接受新申请，存量待审核申请仍可正常审核' : '模板已重新启用');
      setStatusTarget(null);
      qc.invalidateQueries();
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '操作失败');
    } finally {
      setActing(false);
    }
  };

  const items = q.data?.items || [];
  return (
    <div className="stack-16">
      <PageHeader
        title="文号模板"
        subtitle={canManage ? '管理公文文号结构、年份与起始序号；已产生号码的模板结构自动锁定' : '查看当前工作区可用的公文模板格式说明与样例'}
        actions={canManage ? <Link to="/templates/builder" className="btn btn-primary px-4 py-2 text-sm"><Plus size={16} className="mr-1" />新建模板</Link> : undefined}
      />

      <Card>
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between flex-wrap wrap-spaced">
          <div className="flex items-center inline-8">
            {isFullViewer && (
              <div className="inline-flex rounded-lg bg-slate-100 p-1">
                <button type="button" onClick={() => setStatusFilter('')} className={'px-3 py-1 text-xs rounded-md border-0 cursor-pointer ' + (!statusFilter ? 'bg-white shadow-sm text-blue-600 font-semibold' : 'bg-transparent text-slate-600')}>全部</button>
                <button type="button" onClick={() => setStatusFilter('active')} className={'px-3 py-1 text-xs rounded-md border-0 cursor-pointer ' + (statusFilter === 'active' ? 'bg-white shadow-sm text-blue-600 font-semibold' : 'bg-transparent text-slate-600')}>启用中</button>
                <button type="button" onClick={() => setStatusFilter('disabled')} className={'px-3 py-1 text-xs rounded-md border-0 cursor-pointer ' + (statusFilter === 'disabled' ? 'bg-white shadow-sm text-blue-600 font-semibold' : 'bg-transparent text-slate-600')}>已停用</button>
              </div>
            )}
            <span className="text-xs text-slate-500">共 {items.length} 个模板</span>
          </div>
          {isFullViewer && (
            <div className="text-xs text-slate-500 flex items-center">
              <Lock size={12} className="mr-1" />生成或审核记录产生后，年份与格式不可直接覆盖，需克隆新模板
            </div>
          )}
        </div>
        {q.isLoading ? <Spinner /> : items.length ? (
          <div className="p-5 grid-cards-3" style={{ alignItems: 'stretch' }}>
            {items.map((t) => (
              <div key={t.id} className="rounded-xl bg-white border border-slate-200 p-5 flex flex-col justify-between shadow-sm">
                <div>
                  <div className="flex items-start justify-between">
                    <h3 className="font-semibold text-slate-900 text-[15px] m-0">{t.name}</h3>
                    <StatusBadge status={t.status} />
                  </div>
                  <div className="mt-2 flex items-center inline-6 flex-wrap">
                    <Badge tone="blue">{t.year} 年</Badge>
                    {t.locked && <Badge tone="amber">格式已锁定</Badge>}
                    <span className="text-xs text-slate-500">编码 {t.code}</span>
                  </div>
                  <div className="mt-4 rounded-xl bg-slate-50 border border-slate-200/80 p-3.5">
                    <div className="text-[11px] text-slate-500 mb-1.5">格式样例预览（序号 {t.start_number} 示意）</div>
                    <div className="font-semibold text-slate-900 text-[16px] tracking-wide break-all">{t.preview_sample}</div>
                  </div>
                  <div className="mt-3"><TemplateBlocksVisual blocks={t.blocks} /></div>
                  <div className="mt-4 grid grid-cols-3 gap-2 text-center text-xs text-slate-500">
                    <div className="rounded bg-slate-50 py-1.5"><div className="font-semibold text-slate-800">{t.available_count}</div>可用池</div>
                    <div className="rounded bg-slate-50 py-1.5"><div className="font-semibold text-slate-800">{t.reserved_count}</div>待审核占用</div>
                    <div className="rounded bg-slate-50 py-1.5"><div className="font-semibold text-slate-800">{t.application_count}</div>累计申请</div>
                  </div>
                </div>
                <div className="mt-4 pt-3 border-t border-slate-100 flex items-center justify-between flex-wrap wrap-spaced">
                  <span className="text-[11px] text-slate-400">{formatDateTime(t.updated_at).slice(0, 16)}</span>
                  <div className="flex items-center inline-4">
                    <Button size="sm" variant="ghost" onClick={() => setDetail(t)}><Eye size={13} className="mr-1" />格式说明</Button>
                    {canManage && (
                      <>
                        <Link to={'/templates/builder?edit=' + t.id} className="btn btn-ghost px-2 py-1 text-xs"><Pencil size={13} className="mr-1" />{t.locked ? '查看/更名' : '编辑'}</Link>
                        <Button size="sm" variant="ghost" onClick={() => setCloneTarget(t)}><CopyPlus size={13} className="mr-1" />克隆</Button>
                        <Button size="sm" variant={t.status === 'active' ? 'danger-soft' : 'secondary'} onClick={() => setStatusTarget(t)}>
                          {t.status === 'active' ? '停用' : '启用'}
                        </Button>
                      </>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        ) : <EmptyState title="没有匹配的模板" action={canManage ? <Button variant="primary" onClick={() => navigate('/templates/builder')}>新建第一个模板</Button> : undefined} />}
      </Card>

      <Modal open={Boolean(detail)} title="模板格式说明" subtitle={detail ? detail.name + ' · ' + detail.year + ' 年' : ''} onClose={() => setDetail(null)} width={580}
        footer={<Button onClick={() => setDetail(null)}>关闭</Button>}>
        {detail && (
          <div className="stack-14">
            <div>
              <div className="text-xs text-slate-500 mb-2">文号组成结构（按从左到右顺序）</div>
              <TemplateBlocksVisual blocks={detail.blocks} />
            </div>
            <div className="rounded-xl bg-blue-50/80 p-4 text-center">
              <div className="text-xs text-blue-700 mb-1">渲染效果示例</div>
              <div className="text-xl font-bold text-blue-950">{detail.preview_sample}</div>
              <div className="text-xs text-slate-500 mt-2">实际申请时年份由模板固定年份生成，文号序号由系统按可用最小号分配。</div>
            </div>
            <p className="text-xs text-slate-500 m-0">文号一旦申请成功即形成永久显示快照，后续调整模板名称或克隆新版本都不会改变已提交或已通过的文号。</p>
          </div>
        )}
      </Modal>

      <CloneTemplateModal
        template={cloneTarget}
        workspaceId={wsId}
        open={Boolean(cloneTarget)}
        onClose={() => setCloneTarget(null)}
        onCloned={() => {
          setCloneTarget(null);
          qc.invalidateQueries();
        }}
      />

      <ConfirmModal
        open={Boolean(statusTarget)}
        title={statusTarget?.status === 'active' ? '停用文号模板' : '启用文号模板'}
        description={statusTarget?.status === 'active'
          ? '停用后成员不能再通过该模板发起新申请，但已经提交的待审核申请仍可正常审核、驳回或取消。'
          : '启用后该模板将重新出现在成员的可申请模板列表中。'}
        confirmText={statusTarget?.status === 'active' ? '确认停用' : '确认启用'}
        danger={statusTarget?.status === 'active'}
        loading={acting}
        onClose={() => setStatusTarget(null)}
        onConfirm={toggleStatus}
      />
    </div>
  );
}

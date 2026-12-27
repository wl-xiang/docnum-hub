import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { ArrowRight, CheckCircle2, Clock, FilePlus2, Layers } from 'lucide-react';
import { apiRequest } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { ApplicationItem, Paged, TemplateItem } from '../types';
import { AlertBox, Badge, Card, CopyButton, EmptyState, PageHeader, Spinner, StatusBadge } from '../components/ui';
import { formatDateTime } from '../api/client';
import { useWorkspaceDetail } from '../components/layout/AppLayout';

interface NumbersResp { summary: { available: number; reserved: number; allocated: number; voided: number; blocked: number } }

export default function DashboardPage() {
  const { currentWorkspaceId, currentWorkspace, user } = useAuth();
  const wsId = currentWorkspaceId;
  const wsDetail = useWorkspaceDetail();
  const canReview = Boolean(currentWorkspace?.can_review);

  const templatesQ = useQuery({
    queryKey: ['dashboard-templates', wsId],
    queryFn: () => apiRequest<{ items: TemplateItem[] }>('/workspaces/' + wsId + '/templates?status=active'),
    enabled: Boolean(wsId),
  });
  const myPendingQ = useQuery({
    queryKey: ['dashboard-my-pending', wsId],
    queryFn: () => apiRequest<Paged<ApplicationItem>>('/workspaces/' + wsId + '/applications?mine=1&status=pending&page_size=1'),
    enabled: Boolean(wsId && currentWorkspace?.is_member),
  });
  const reviewPendingQ = useQuery({
    queryKey: ['dashboard-review-pending', wsId],
    queryFn: () => apiRequest<Paged<ApplicationItem>>('/workspaces/' + wsId + '/applications?status=pending&page_size=1'),
    enabled: Boolean(wsId && canReview),
  });
  const recentQ = useQuery({
    queryKey: ['dashboard-recent', wsId],
    queryFn: () => apiRequest<Paged<ApplicationItem>>('/workspaces/' + wsId + '/applications?mine=1&page=1&page_size=5'),
    enabled: Boolean(wsId && currentWorkspace?.is_member),
  });
  const numbersQ = useQuery({
    queryKey: ['dashboard-numbers', wsId],
    queryFn: () => apiRequest<NumbersResp>('/workspaces/' + wsId + '/numbers?page_size=1'),
    enabled: Boolean(wsId),
  });

  const templates = templatesQ.data?.items || [];
  const activeInfo = wsDetail.data;
  const notMember = currentWorkspace && !currentWorkspace.is_member && !user?.is_super_admin;

  return (
    <div className="stack-20">
      <PageHeader
        title={'你好，' + (user?.display_name || '')}
        subtitle={currentWorkspace ? '当前工作区：' + currentWorkspace.name : '请选择或创建工作区后开始使用'}
        actions={<Link to="/apply" className="btn btn-primary px-4 py-2 text-sm"><FilePlus2 size={16} className="mr-1.5" />申请文号</Link>}
      />

      {!currentWorkspace && <AlertBox kind="info">你当前没有可访问的工作区。请联系超级管理员将你加入相应工作区。</AlertBox>}
      {notMember && <AlertBox kind="info">你可以查看此工作区的管理概览，但申请文号需要成员身份。如需申请请联系管理员添加成员。</AlertBox>}

      {currentWorkspace && (
        <>
          <div className="stat-grid">
            <Card className="p-5">
              <div className="text-xs text-slate-500">启用中的文号模板</div>
              <div className="mt-2 text-3xl font-semibold text-slate-900">{templates.length}</div>
              <div className="mt-2 text-xs text-slate-500">工作区模板共 {activeInfo?.active_template_count ?? templates.length} 个可用</div>
            </Card>
            <Card className="p-5">
              <div className="flex items-center justify-between"><span className="text-xs text-slate-500">我的待审核申请</span><Clock size={16} className="text-amber-500" /></div>
              <div className="mt-2 text-3xl font-semibold text-slate-900">{currentWorkspace.is_member ? (myPendingQ.data?.total ?? '—') : '—'}</div>
              <div className="mt-2 text-xs text-slate-500">待审核号码不会自动过期</div>
            </Card>
            <Card className="p-5">
              <div className="flex items-center justify-between"><span className="text-xs text-slate-500">{canReview ? '待我审核队列' : '已分配文号'}</span><CheckCircle2 size={16} className="text-green-600" /></div>
              <div className="mt-2 text-3xl font-semibold text-slate-900">{canReview ? (reviewPendingQ.data?.total ?? '—') : (numbersQ.data?.summary.allocated ?? '—')}</div>
              <div className="mt-2 text-xs text-slate-500">{canReview ? '需要审核员及时处理' : '已审核通过并永久分配'}</div>
            </Card>
            <Card className="p-5">
              <div className="flex items-center justify-between"><span className="text-xs text-slate-500">号码池回池可用数</span><Layers size={16} className="text-blue-600" /></div>
              <div className="mt-2 text-3xl font-semibold text-slate-900">{numbersQ.data?.summary.available ?? '—'}</div>
              <div className="mt-2 text-xs text-slate-500">取消/驳回回收后可优先分配</div>
            </Card>
          </div>

          <div className="grid-cards-3">
            <Card className="p-5">
              <h3 className="text-sm font-semibold m-0">1. 选择文号模板</h3>
              <p className="text-xs text-slate-500 mt-2 mb-4">按公文种类选择已启用的模板，实时查看格式示意。</p>
              <Link to="/apply" className="text-sm text-blue-600 font-medium inline-flex items-center">去申请<ArrowRight size={14} className="ml-1" /></Link>
            </Card>
            <Card className="p-5">
              <h3 className="text-sm font-semibold m-0">2. 提交并锁定号码</h3>
              <p className="text-xs text-slate-500 mt-2 mb-4">每次申请分配 1 个号码并进入待审核状态，双击或重试不会重复占号。</p>
              <Link to="/my" className="text-sm text-blue-600 font-medium inline-flex items-center">查看我的申请<ArrowRight size={14} className="ml-1" /></Link>
            </Card>
            <Card className="p-5">
              <h3 className="text-sm font-semibold m-0">3. 审核通过即正式生效</h3>
              <p className="text-xs text-slate-500 mt-2 mb-4">审核员通过后号码永久分配；取消或驳回才回池，已分配号码可作废但不回池。</p>
              {canReview && <Link to="/review" className="text-sm text-blue-600 font-medium inline-flex items-center">进入审核队列<ArrowRight size={14} className="ml-1" /></Link>}
            </Card>
          </div>

          <Card className="p-5">
            <div className="flex items-center justify-between mb-4">
              <h2 className="text-base font-semibold m-0">我的最近申请</h2>
              <Link to="/my" className="text-xs text-blue-600 font-medium">查看全部</Link>
            </div>
            {recentQ.isLoading ? <Spinner /> : recentQ.data?.items.length ? (
              <div className="overflow-x-auto">
                <table className="data-table">
                  <thead><tr><th>文号</th><th>模板</th><th>状态</th><th>申请时间</th><th>操作</th></tr></thead>
                  <tbody>
                    {recentQ.data.items.map((app) => (
                      <tr key={app.id}>
                        <td className="font-medium text-slate-900">{app.display_snapshot}</td>
                        <td>{app.template_name_snapshot}</td>
                        <td><StatusBadge status={app.status} /></td>
                        <td className="text-xs text-slate-500">{formatDateTime(app.created_at)}</td>
                        <td><CopyButton text={app.display_snapshot} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : <EmptyState title="还没有申请记录" description="从「申请文号」入口选择模板即可提交第一条申请" action={<Link to="/apply" className="btn btn-primary px-4 py-2 text-sm">立即申请</Link>} />}
          </Card>

          <Card className="p-5">
            <div className="flex items-center justify-between mb-3">
              <h2 className="text-base font-semibold m-0">当前可用模板速览</h2>
              <Link to="/templates" className="text-xs text-blue-600 font-medium">全部模板</Link>
            </div>
            {templates.length ? (
              <div className="grid-cards-3">
                {templates.slice(0, 6).map((t) => (
                  <div key={t.id} className="rounded-xl border border-slate-200 bg-white p-4">
                    <div className="flex items-center justify-between"><span className="font-medium text-slate-800">{t.name}</span><Badge tone="blue">{t.year}</Badge></div>
                    <div className="mt-3 rounded-lg bg-slate-50 px-3 py-2.5 font-semibold text-slate-900 tracking-wide">{t.preview_sample}</div>
                    <div className="mt-2 text-xs text-slate-500">示例格式（序号以实际分配为准）</div>
                  </div>
                ))}
              </div>
            ) : <EmptyState title="暂无启用的模板" description={currentWorkspace.can_manage || user?.is_super_admin ? '请前往「文号模板」创建第一个文号模板' : '请联系工作区管理员创建并启用模板'} />}
          </Card>
        </>
      )}
    </div>
  );
}

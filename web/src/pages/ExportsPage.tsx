import { FormEvent, useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Download, Play, RefreshCw } from 'lucide-react';
import { apiRequest, ApiError, downloadJobFile, formatBytes, formatDateTime } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { ExportJob, ExportListResponse, TemplateItem, WorkspaceSettings } from '../types';
import {
  AlertBox, Badge, Button, Card, Checkbox, EmptyState, Field, Input, PageHeader, Pagination, Select, Spinner, StatusBadge, useToast,
} from '../components/ui';

const timezoneOptions = ['Asia/Shanghai', 'Asia/Hong_Kong', 'Asia/Macau', 'Asia/Taipei', 'Asia/Singapore', 'Asia/Tokyo', 'Asia/Seoul', 'UTC'];

export default function ExportsPage() {
  const { currentWorkspaceId } = useAuth();
  const wsId = currentWorkspaceId;
  const { toast } = useToast();
  const qc = useQueryClient();
  const [page, setPage] = useState(1);

  // 定时设置表单
  const [exportEnabled, setExportEnabled] = useState(true);
  const [exportTime, setExportTime] = useState('18:00');
  const [exportTz, setExportTz] = useState('Asia/Shanghai');
  const [retention, setRetention] = useState('10');
  const [savingSettings, setSavingSettings] = useState(false);

  // 手动导出筛选
  const [filterStatus, setFilterStatus] = useState('approved');
  const [filterTemplate, setFilterTemplate] = useState('');
  const [dateFrom, setDateFrom] = useState('');
  const [dateTo, setDateTo] = useState('');
  const [trackedJobId, setTrackedJobId] = useState('');
  const [triggering, setTriggering] = useState(false);
  const [downloading, setDownloading] = useState(false);

  const settingsQ = useQuery({
    queryKey: ['ws-settings', wsId],
    queryFn: () => apiRequest<WorkspaceSettings>('/workspaces/' + wsId + '/settings'),
    enabled: Boolean(wsId),
  });
  useEffect(() => {
    const s = settingsQ.data;
    if (s) {
      setExportEnabled(Boolean(s.export_enabled));
      setExportTime(s.export_time);
      setExportTz(s.export_timezone);
      setRetention(String(s.export_retention_count));
    }
  }, [settingsQ.data]);

  const templatesQ = useQuery({
    queryKey: ['templates-all', wsId],
    queryFn: () => apiRequest<{ items: TemplateItem[] }>('/workspaces/' + wsId + '/templates'),
    enabled: Boolean(wsId),
  });

  const listQ = useQuery({
    queryKey: ['export-jobs', wsId, page],
    queryFn: () => apiRequest<ExportListResponse>('/workspaces/' + wsId + '/exports?page=' + page + '&page_size=15'),
    enabled: Boolean(wsId),
    refetchInterval: 4000,
  });

  const trackedQ = useQuery({
    queryKey: ['export-job-track', trackedJobId],
    queryFn: () => apiRequest<{ job: ExportJob }>('/exports/' + trackedJobId),
    enabled: Boolean(trackedJobId),
    refetchInterval: (query) => {
      const job = query.state.data?.job;
      if (!job || job.status === 'pending' || job.status === 'running') return 1500;
      return false;
    },
  });

  const trackedJob = trackedQ.data?.job;
  const latest = listQ.data?.latest_succeeded;

  useEffect(() => {
    if (trackedJob && (trackedJob.status === 'succeeded' || trackedJob.status === 'failed')) {
      qc.invalidateQueries({ queryKey: ['export-jobs', wsId] });
    }
  }, [trackedJob?.id, trackedJob?.status, wsId, qc]);

  const saveSettings = async (e: FormEvent) => {
    e.preventDefault();
    setSavingSettings(true);
    try {
      await apiRequest('/workspaces/' + wsId + '/settings', {
        method: 'PUT',
        body: {
          export_enabled: exportEnabled,
          export_time: exportTime,
          export_timezone: exportTz,
          export_retention_count: Number(retention),
        },
      });
      toast('success', '定时导出设置已保存并热生效（无需重启服务）');
      qc.invalidateQueries({ queryKey: ['ws-settings', wsId] });
      qc.invalidateQueries({ queryKey: ['export-jobs', wsId] });
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '保存设置失败');
    } finally {
      setSavingSettings(false);
    }
  };

  const runExport = async () => {
    setTriggering(true);
    try {
      const body: Record<string, string> = {};
      if (filterStatus) body.status = filterStatus;
      if (filterTemplate) body.template_id = filterTemplate;
      if (dateFrom) body.date_from = dateFrom;
      if (dateTo) body.date_to = dateTo;
      const res = await apiRequest<{ job: ExportJob; created: boolean }>('/workspaces/' + wsId + '/exports/run', { method: 'POST', body });
      setTrackedJobId(res.job.id);
      if (res.created) {
        toast('success', '已加入导出队列，正在后台生成 Excel');
      } else {
        toast('info', '当前已有导出任务正在处理，已复用并跟踪该任务，避免重复生成');
      }
      qc.invalidateQueries({ queryKey: ['export-jobs', wsId] });
    } catch (err) {
      toast('error', err instanceof ApiError ? err.message : '触发导出失败');
    } finally {
      setTriggering(false);
    }
  };

  const download = async (job: ExportJob) => {
    if (!job.has_file) {
      toast('error', job.status === 'failed' ? '导出失败：' + (job.error_message || '未知原因') : '该导出文件不存在或已被保留策略清理');
      return;
    }
    setDownloading(true);
    try {
      await downloadJobFile(job.id, job.file_name || ('export-' + job.id.slice(0, 8) + '.xlsx'));
      toast('success', '文件已开始下载');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : '下载失败');
    } finally {
      setDownloading(false);
    }
  };

  const filterText = (j: ExportJob) => {
    const parts: string[] = [];
    if (j.filter?.status) parts.push('状态=' + j.filter.status);
    if (j.filter?.date_from || j.filter?.date_to) parts.push((j.filter.date_from || '起') + ' 至 ' + (j.filter.date_to || '今'));
    if (j.filter?.template_id) parts.push('指定模板');
    return parts.length ? parts.join('，') : '全部范围';
  };

  return (
    <div className="stack-16">
      <PageHeader
        title="导出中心"
        subtitle="导出已审批通过的文号台账 Excel；定时任务与工作区时区热重排"
        actions={
          <Button variant="secondary" onClick={() => qc.invalidateQueries({ queryKey: ['export-jobs', wsId] })}>
            <RefreshCw size={14} className="mr-1.5" />刷新任务
          </Button>
        }
      />

      {trackedJob && (
        <AlertBox kind={trackedJob.status === 'failed' ? 'error' : trackedJob.status === 'succeeded' ? 'success' : 'info'}>
          <div className="flex items-center justify-between flex-wrap wrap-spaced">
            <div>
              正在跟踪任务 <span className="font-mono text-xs">{trackedJob.id.slice(0, 8)}</span>：
              <StatusBadge status={trackedJob.status} />
              {trackedJob.status === 'succeeded' && <span className="ml-2">共 {trackedJob.row_count} 行（{formatBytes(trackedJob.file_size)}）</span>}
              {trackedJob.status === 'failed' && <span className="ml-2">{trackedJob.error_message}</span>}
            </div>
            <div className="flex items-center inline-8">
              {trackedJob.status === 'succeeded' && trackedJob.has_file && <Button size="sm" variant="primary" loading={downloading} onClick={() => download(trackedJob)}>立即下载</Button>}
              <Button size="sm" variant="ghost" onClick={() => setTrackedJobId('')}>关闭提示</Button>
            </div>
          </div>
        </AlertBox>
      )}

      <div className="grid-cards-2" style={{ alignItems: 'start' }}>
        <Card>
          <form onSubmit={saveSettings} className="p-5 stack-14">
            <h3 className="text-base font-semibold text-slate-900 m-0">定时导出设置</h3>
            <Checkbox checked={exportEnabled} onChange={setExportEnabled} className="text-sm text-slate-800 font-medium">
              启用每日定时自动导出（默认仅导出审核通过记录）
            </Checkbox>
            <div className="grid-cards-2">
              <Field label="每日执行时间" required hint="按下方时区解释，24 小时制">
                <Input type="time" value={exportTime} onChange={(e) => setExportTime(e.target.value)} required />
              </Field>
              <Field label="时区（IANA）" required>
                <Select value={exportTz} onChange={(e) => setExportTz(e.target.value)} required>
                  {exportTz && timezoneOptions.indexOf(exportTz) < 0 && <option value={exportTz}>{exportTz}</option>}
                  <option value="Asia/Shanghai">Asia/Shanghai（中国标准时间 UTC+8）</option>
                  <option value="Asia/Hong_Kong">Asia/Hong_Kong（香港时间 UTC+8）</option>
                  <option value="Asia/Macau">Asia/Macau（澳门时间 UTC+8）</option>
                  <option value="Asia/Taipei">Asia/Taipei（台北时间 UTC+8）</option>
                  <option value="Asia/Singapore">Asia/Singapore（新加坡时间 UTC+8）</option>
                  <option value="Asia/Tokyo">Asia/Tokyo（日本时间 UTC+9）</option>
                  <option value="Asia/Seoul">Asia/Seoul（韩国时间 UTC+9）</option>
                  <option value="UTC">UTC（协调世界时）</option>
                </Select>
              </Field>
            </div>
            <Field label="成功文件保留份数" required hint="超出的历史文件会自动清理；任务记录仍保留并提示文件已过期，范围 1–100 份">
              <Input type="number" min={1} max={100} value={retention} onChange={(e) => setRetention(e.target.value)} required />
            </Field>
            <div className="rounded-lg bg-slate-50 p-3 text-xs text-slate-600 space-y-1">
              <div>下一次定时触发：<span className="font-semibold text-slate-800">{formatDateTime(settingsQ.data?.next_run_at)}</span></div>
              <div>下一次计划时间预览：{settingsQ.data?.export_enabled ? (exportTime + '（' + exportTz + '）') : '未启用定时任务'}</div>
            </div>
            <div><Button type="submit" variant="primary" loading={savingSettings}>保存定时设置</Button></div>
          </form>
        </Card>

        <Card>
          <div className="p-5 stack-14">
            <h3 className="text-base font-semibold text-slate-900 m-0">手动立即导出</h3>
            <p className="text-xs text-slate-500 m-0">筛选条件只会作用在本次手动导出上；与右侧「下载最近导出」互不混淆。同一工作区已有任务运行时自动复用当前任务。</p>
            <div className="grid-cards-2">
              <Field label="申请状态筛选">
                <Select value={filterStatus} onChange={(e) => setFilterStatus(e.target.value)}>
                  <option value="approved">仅已通过（默认台账）</option>
                  <option value="pending">仅待审核</option>
                  <option value="rejected">仅已驳回</option>
                  <option value="cancelled">仅已取消</option>
                  <option value="voided">仅已作废</option>
                  <option value="">全部状态</option>
                </Select>
              </Field>
              <Field label="模板筛选">
                <Select value={filterTemplate} onChange={(e) => setFilterTemplate(e.target.value)}>
                  <option value="">全部模板</option>
                  {(templatesQ.data?.items || []).map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
                </Select>
              </Field>
            </div>
            <div className="grid-cards-2">
              <Field label="开始日期（申请日期）"><Input type="date" value={dateFrom} onChange={(e) => setDateFrom(e.target.value)} /></Field>
              <Field label="结束日期（含当日）"><Input type="date" value={dateTo} onChange={(e) => setDateTo(e.target.value)} /></Field>
            </div>
            <div className="flex items-center inline-10 pt-1 flex-wrap">
              <Button variant="primary" loading={triggering} onClick={runExport}><Play size={15} className="mr-1.5" />立即导出</Button>
              {latest ? (
                <Button variant="secondary" loading={downloading} onClick={() => download(latest)}>
                  <Download size={15} className="mr-1.5" />下载最近导出（{formatBytes(latest.file_size)}）
                </Button>
              ) : (
                <span className="text-xs text-slate-400">暂无最近一次成功的导出文件</span>
              )}
            </div>
            <div className="text-xs text-slate-500 border-t border-slate-100 pt-3">
              最近成功导出：{latest ? formatDateTime(latest.finished_at || latest.created_at) + '（共 ' + latest.row_count + ' 行）' : '—'}
            </div>
          </div>
        </Card>
      </div>

      <Card>
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between">
          <h3 className="font-semibold text-slate-800 text-sm m-0">导出任务历史</h3>
          <span className="text-xs text-slate-500">保留策略只删除过期 xlsx 文件，审计记录不删除</span>
        </div>
        {listQ.isLoading ? <Spinner /> : listQ.data?.items.length ? (
          <>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead><tr><th>触发方式</th><th>状态</th><th>筛选范围</th><th>行数 / 大小</th><th>时间</th><th>操作</th></tr></thead>
                <tbody>
                  {listQ.data.items.map((j) => (
                    <tr key={j.id}>
                      <td><Badge tone={j.trigger_type === 'scheduled' ? 'blue' : 'slate'}>{j.trigger_type === 'scheduled' ? '定时任务' : '手动触发'}</Badge></td>
                      <td>
                        <StatusBadge status={j.status} />
                        {j.status === 'failed' && j.error_message && <div className="text-[11px] text-red-600 mt-1 max-w-xs break-all" title={j.error_message}>{j.error_message}</div>}
                      </td>
                      <td className="text-xs text-slate-600">{filterText(j)}</td>
                      <td className="text-xs">{j.status === 'succeeded' ? j.row_count + ' 行 · ' + formatBytes(j.file_size) : '—'}</td>
                      <td className="text-xs text-slate-500">
                        <div>发起：{formatDateTime(j.created_at)}</div>
                        <div>完成：{formatDateTime(j.finished_at)}</div>
                      </td>
                      <td>
                        {j.status === 'succeeded' && (j.has_file ? (
                          <Button size="sm" variant="secondary" loading={downloading} onClick={() => download(j)}>下载 xlsx</Button>
                        ) : <span className="text-xs text-slate-400">文件已按策略过期清理</span>)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pagination page={page} pageSize={15} total={listQ.data.total} onChange={setPage} />
          </>
        ) : <EmptyState title="暂无导出记录" description="配置定时导出或点击上方「立即导出」生成第一份台账" />}
      </Card>
    </div>
  );
}

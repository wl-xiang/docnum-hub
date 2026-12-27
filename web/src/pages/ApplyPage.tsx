import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { FilePlus2, Info, RotateCcw } from 'lucide-react';
import { apiRequest, ApiError, makeIdempotencyKey } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { TakeResult, TemplateItem } from '../types';
import { renderBlocksPreview } from '../utils/template';
import { TemplateBlocksVisual } from '../components/TemplateBlocksVisual';
import { AlertBox, Badge, Button, Card, CopyButton, EmptyState, PageHeader, Spinner } from '../components/ui';

export default function ApplyPage() {
  const { currentWorkspaceId, currentWorkspace } = useAuth();
  const wsId = currentWorkspaceId;
  const [searchParams] = useSearchParams();
  const [selectedId, setSelectedId] = useState('');
  const [sampleNum, setSampleNum] = useState(1);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<TakeResult | null>(null);
  const idemKeyRef = useRef(makeIdempotencyKey());

  const templatesQ = useQuery({
    queryKey: ['templates', wsId, 'active'],
    queryFn: () => apiRequest<{ items: TemplateItem[] }>('/workspaces/' + wsId + '/templates?status=active'),
    enabled: Boolean(wsId),
  });

  useEffect(() => {
    const items = templatesQ.data?.items || [];
    const fromQuery = searchParams.get('template');
    if (!selectedId || !items.some((t) => t.id === selectedId)) {
      const next = (fromQuery && items.some((t) => t.id === fromQuery)) ? fromQuery : (items[0]?.id || '');
      setSelectedId(next);
      idemKeyRef.current = makeIdempotencyKey();
      setResult(null);
    }
  }, [templatesQ.data, selectedId, searchParams]);

  const selected = useMemo(
    () => (templatesQ.data?.items || []).find((t) => t.id === selectedId) || null,
    [templatesQ.data, selectedId],
  );

  const selectTemplate = (id: string) => {
    if (id === selectedId) return;
    setSelectedId(id);
    setError('');
    setResult(null);
    setSampleNum(1);
    idemKeyRef.current = makeIdempotencyKey();
  };

  const submit = async () => {
    if (!selected || submitting || result) return;
    setSubmitting(true);
    setError('');
    try {
      const res = await apiRequest<TakeResult>('/workspaces/' + wsId + '/applications', {
        method: 'POST',
        body: { template_id: selected.id, idempotency_key: idemKeyRef.current },
      });
      setResult(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '网络连接异常，请点击下方按钮使用同一请求重试（不会重复占号）');
    } finally {
      setSubmitting(false);
    }
  };

  const resetForNext = () => {
    idemKeyRef.current = makeIdempotencyKey();
    setResult(null);
    setError('');
    setSampleNum(1);
  };

  if (!currentWorkspace) return <EmptyState title="请先选择工作区" />;
  if (!currentWorkspace.is_member) return <AlertBox kind="info">申请文号需要当前工作区的成员身份。超级管理员如需申请，请让管理员将其加入成员列表。</AlertBox>;

  return (
    <div className="stack-20">
      <PageHeader title="申请文号" subtitle="一次申请分配一个文号；提交后进入待审核状态，审核通过后正式生效" />
      <div className="grid-cards-2" style={{ gridTemplateColumns: 'minmax(0, 5fr) minmax(0, 4fr)', alignItems: 'start' }}>
        <div className="stack-12">
          <h3 className="text-sm font-semibold text-slate-700 m-0 px-1">选择文号模板</h3>
          {templatesQ.isLoading ? <Card className="p-6"><Spinner /></Card> : templatesQ.data?.items.length ? (
            <div className="stack-10">
              {templatesQ.data.items.map((t) => {
                const active = t.id === selectedId;
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => selectTemplate(t.id)}
                    className={'w-full text-left rounded-card p-4 transition-all cursor-pointer border ' + (active ? 'bg-white border-blue-500 shadow-card' : 'bg-white/90 border-slate-200 hover:border-blue-300')}
                    style={{ boxShadow: active ? '0 0 0 3px rgba(37,99,235,0.10)' : undefined }}
                  >
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-slate-900">{t.name}</span>
                      {active ? <Badge tone="blue">已选择</Badge> : <span className="text-xs text-slate-400">点击选择</span>}
                    </div>
                    <div className="mt-2.5 rounded-lg bg-slate-50 px-3 py-2 font-semibold text-slate-900 text-base tracking-wide">{t.preview_sample}</div>
                    <div className="mt-2 text-xs text-slate-500">编码 {t.code} · 起始序号 {t.start_number}</div>
                  </button>
                );
              })}
            </div>
          ) : <Card className="p-4"><EmptyState title="当前工作区没有启用的模板" description="请联系管理员在「文号模板」中创建并启用模板" /></Card>}
        </div>

        <Card className="p-6">
          <h3 className="text-base font-semibold m-0 mb-4">确认申请信息</h3>
          {!selected ? (
            <EmptyState title="请选择一个模板" />
          ) : result ? (
            <div className="stack-16">
              <AlertBox kind="success">
                <span className="font-semibold">{result.idempotent_replay ? '重复提交已安全拦截，返回原申请' : '文号已为你锁定，申请提交成功'}</span>
              </AlertBox>
              <div className="rounded-xl bg-blue-50 border border-blue-100 p-5 text-center">
                <div className="text-xs text-blue-700 mb-2">分配到的公文文号（待审核）</div>
                <div className="text-2xl font-bold text-blue-900 tracking-wide leading-relaxed">{result.display_snapshot}</div>
                <div className="mt-2 text-xs text-slate-500">数值序号：{result.number} · 状态：待审核</div>
              </div>
              <div className="flex items-center justify-center inline-10">
                <CopyButton text={result.display_snapshot} label="复制文号" size="md" />
                <Link to="/my" className="btn btn-secondary px-3.5 py-2 text-sm">前往我的申请</Link>
              </div>
              <Button variant="ghost" className="w-full" onClick={resetForNext}>
                <RotateCcw size={14} className="mr-1.5" />继续申请新的文号
              </Button>
            </div>
          ) : (
            <div className="stack-16">
              <div>
                <div className="text-xs text-slate-500 mb-1">所选模板</div>
                <div className="font-semibold text-slate-900">{selected.name}</div>
              </div>
              <div>
                <div className="text-xs text-slate-500 mb-2">文号结构组成</div>
                <TemplateBlocksVisual blocks={selected.blocks} />
              </div>
              <div className="rounded-xl bg-slate-50 border border-slate-200 p-4">
                <div className="flex items-center justify-between mb-2">
                  <span className="text-xs text-slate-500">格式示意预览（非最终号码）</span>
                  <label className="text-xs text-slate-500 flex items-center">
                    样例序号
                    <input
                      type="number"
                      min={1}
                      max={999999}
                      value={sampleNum}
                      onChange={(e) => setSampleNum(Math.max(1, Number(e.target.value) || 1))}
                      className="ml-2 w-20 rounded border border-slate-300 px-2 py-0.5 text-xs"
                    />
                  </label>
                </div>
                <div className="text-xl font-semibold text-slate-900 tracking-wide break-all">
                  {renderBlocksPreview(selected.blocks, selected.year, sampleNum)}
                </div>
              </div>
              <AlertBox kind="info">
                实际文号由系统按“最小可用号优先”规则分配并唯一锁定，预览中的样例序号仅供参考。请勿因重复点击重复申请。
              </AlertBox>
              {error && <AlertBox kind="error">{error}</AlertBox>}
              <Button variant="primary" size="lg" className="w-full" loading={submitting} onClick={submit}>
                <FilePlus2 size={17} className="mr-1.5" />提交申请并锁定文号
              </Button>
              {error && (
                <div className="text-center">
                  <Button variant="secondary" size="sm" onClick={submit} loading={submitting}>
                    <Info size={13} className="mr-1" />使用原幂等键安全重试
                  </Button>
                </div>
              )}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}

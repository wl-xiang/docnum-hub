import { useEffect, useMemo, useRef, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  DndContext, DragOverlay, PointerSensor, closestCenter, useDraggable, useDroppable, useSensor, useSensors,
} from '@dnd-kit/core';
import type { DragEndEvent, DragStartEvent } from '@dnd-kit/core';
import { SortableContext, arrayMove, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import {
  ArrowDown, ArrowLeft, ArrowUp, CopyPlus, GripVertical, Hash, Plus, Save, Sparkles, Trash2, Type, Calendar,
} from 'lucide-react';
import { apiRequest, ApiError, makeUUID } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { TemplateBlock, TemplateItem } from '../types';
import { renderBlocksPreview, validateBlocksLocal } from '../utils/template';
import { CloneTemplateModal } from '../components/CloneTemplateModal';
import {
  AlertBox, Badge, Button, Card, Field, Input, Spinner, useToast,
} from '../components/ui';

interface CanvasBlock {
  uid: string;
  type: 'text' | 'year' | 'number';
  value?: string | number;
}

type BlockType = CanvasBlock['type'];

function defaultPreset(year: number): CanvasBlock[] {
  return [
    { uid: makeUUID(), type: 'text', value: '政发〔' },
    { uid: makeUUID(), type: 'year', value: year },
    { uid: makeUUID(), type: 'text', value: '〕' },
    { uid: makeUUID(), type: 'number' },
    { uid: makeUUID(), type: 'text', value: '号' },
  ];
}

function paletteLabel(type: BlockType): string {
  return type === 'text' ? '自由文本' : type === 'year' ? '年份块' : '文号块';
}

function PaletteCard({ type, description, icon, onAdd }: { type: BlockType; description: string; icon: ReactNode; onAdd: () => void }) {
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({
    id: 'palette-' + type,
    data: { source: 'palette', blockType: type },
  });
  return (
    <div ref={setNodeRef} className={'builder-palette-card ' + (isDragging ? 'opacity-50' : '')} style={{ opacity: isDragging ? 0.5 : 1 }}>
      <div className="flex items-center justify-between">
        <button type="button" className="flex items-center font-medium text-slate-800 text-sm bg-transparent border-0 p-0 cursor-grab" {...attributes} {...listeners}>
          <GripVertical size={15} className="text-slate-400 mr-1.5" />
          <span className="text-blue-600 mr-1.5 flex items-center">{icon}</span>{paletteLabel(type)}
        </button>
        <button type="button" className="btn btn-ghost px-1.5 py-0.5 text-xs" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); onAdd(); }} aria-label={'添加' + paletteLabel(type)}>
          <Plus size={14} />
        </button>
      </div>
      <p className="text-[11px] text-slate-500 m-0 mt-1 leading-snug">{description}</p>
    </div>
  );
}

function SortableNode({ block, index, total, locked, onChangeText, onRemove, onMove, onSelect, selected }: {
  block: CanvasBlock;
  index: number;
  total: number;
  locked: boolean;
  onChangeText: (uid: string, value: string) => void;
  onRemove: (uid: string) => void;
  onMove: (index: number, delta: number) => void;
  onSelect: (uid: string) => void;
  selected: boolean;
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: block.uid,
    disabled: locked,
    data: { source: 'canvas', uid: block.uid },
  });
  const style: CSSProperties = {
    transform: CSS.Translate.toString(transform),
    transition,
    opacity: isDragging ? 0.45 : 1,
  };
  const accent = block.type === 'year' ? 'bg-blue-50 text-blue-700 border-blue-200' : block.type === 'number' ? 'bg-green-50 text-green-700 border-green-200' : 'bg-slate-100 text-slate-700 border-slate-200';
  return (
    <div
      ref={setNodeRef}
      style={style}
      onClick={() => onSelect(block.uid)}
      className={'node-block px-2.5 py-2 ' + (selected ? 'ring-2 ring-blue-400' : '')}
    >
      <div className="flex items-center justify-between">
        <div className="flex items-center min-w-0 flex-1">
          <button
            type="button"
            aria-label="拖拽排序"
            className={'mr-2 p-0.5 bg-transparent border-0 text-slate-400 ' + (locked ? 'cursor-not-allowed opacity-40' : 'cursor-grab')}
            disabled={locked}
            {...attributes}
            {...listeners}
          >
            <GripVertical size={16} />
          </button>
          <span className={'badge border text-[11px] mr-2 ' + accent}>{paletteLabel(block.type)}</span>
          {block.type === 'text' && (
            <input
              value={String(block.value || '')}
              disabled={locked}
              maxLength={100}
              onChange={(e) => onChangeText(block.uid, e.target.value)}
              onClick={(e) => { e.stopPropagation(); onSelect(block.uid); }}
              placeholder="输入自由文本，如 政发〔"
              className="input-base px-2 py-1 text-sm min-w-0 flex-1"
            />
          )}
          {block.type === 'year' && (
            <span className="font-semibold text-blue-800 tracking-wider">{String(block.value)} <span className="font-normal text-xs text-slate-500">年（随上方模板年份）</span></span>
          )}
          {block.type === 'number' && (
            <span className="font-semibold text-green-800 text-sm">自动递增文号（<code>[x]</code>）</span>
          )}
        </div>
        <div className="flex items-center inline-4 ml-2 shrink-0">
          <button type="button" title="上移" aria-label="上移节点" disabled={locked || index === 0} onClick={(e) => { e.stopPropagation(); onMove(index, -1); }} className="btn btn-ghost p-1">
            <ArrowUp size={14} />
          </button>
          <button type="button" title="下移" aria-label="下移节点" disabled={locked || index === total - 1} onClick={(e) => { e.stopPropagation(); onMove(index, 1); }} className="btn btn-ghost p-1">
            <ArrowDown size={14} />
          </button>
          <button type="button" title="删除节点" aria-label="删除节点" disabled={locked} onClick={(e) => { e.stopPropagation(); onRemove(block.uid); }} className="btn btn-ghost p-1 text-red-500">
            <Trash2 size={14} />
          </button>
        </div>
      </div>
    </div>
  );
}

export default function TemplateBuilderPage() {
  const { currentWorkspaceId, currentWorkspace, user } = useAuth();
  const wsId = currentWorkspaceId;
  const canManage = Boolean(currentWorkspace?.can_manage || user?.is_super_admin);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const editId = searchParams.get('edit') || '';
  const qc = useQueryClient();
  const { toast } = useToast();

  const currentYear = new Date().getFullYear();
  const [name, setName] = useState('机关发文通用模板');
  const [code, setCode] = useState('');
  const [yearText, setYearText] = useState(String(currentYear));
  const [startNumberText, setStartNumberText] = useState('1');
  const [blocks, setBlocks] = useState<CanvasBlock[]>(() => defaultPreset(currentYear));
  const [locked, setLocked] = useState(false);
  const [status, setStatus] = useState('active');
  const [selectedUid, setSelectedUid] = useState<string>('');
  const [sampleNumber, setSampleNumber] = useState(1);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const [activeDragId, setActiveDragId] = useState<string | null>(null);
  const [serverPreview, setServerPreview] = useState<{ format_template: string; preview_sample: string } | null>(null);
  const [previewError, setPreviewError] = useState('');
  const [loadedTpl, setLoadedTpl] = useState<TemplateItem | null>(null);
  const [cloneOpen, setCloneOpen] = useState(false);
  const initKeyRef = useRef('__initial_not_set__');

  const sourceQ = useQuery({
    queryKey: ['builder-templates', wsId],
    queryFn: () => apiRequest<{ items: TemplateItem[] }>('/workspaces/' + wsId + '/templates'),
    enabled: Boolean(wsId && canManage),
  });

  useEffect(() => {
    if (!wsId || !sourceQ.data) return;
    const initKey = editId || '__create_new__';
    if (initKeyRef.current === initKey) return;
    if (editId) {
      const found = sourceQ.data.items.find((t) => t.id === editId);
      if (!found) return;
      initKeyRef.current = initKey;
      setLoadedTpl(found);
      setName(found.name);
      setCode(found.code);
      setYearText(String(found.year));
      setStartNumberText(String(found.start_number));
      setStatus(found.status);
      setLocked(found.locked);
      setBlocks(found.blocks.map((b) => ({ uid: makeUUID(), type: b.type, value: b.value })));
    } else {
      initKeyRef.current = initKey;
      setLoadedTpl(null);
      setName('机关发文通用模板');
      setCode('');
      setYearText(String(currentYear));
      setStartNumberText('1');
      setStatus('active');
      setLocked(false);
      setBlocks(defaultPreset(currentYear));
      setError('');
    }
  }, [editId, sourceQ.data, wsId, currentYear]);

  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const { setNodeRef: setDropRef, isOver } = useDroppable({ id: 'canvas-droppable' });

  const yearNumber = Number(yearText);
  const cleanBlocks: TemplateBlock[] = useMemo(
    () => blocks.map((b) => b.type === 'text' ? { type: 'text', value: String(b.value || '') } : b.type === 'year' ? { type: 'year', value: Number(b.value) || 0 } : { type: 'number' }),
    [blocks],
  );
  const localError = useMemo(() => validateBlocksLocal(cleanBlocks, yearNumber), [cleanBlocks, yearNumber]);

  useEffect(() => {
    if (!canManage || !wsId) return undefined;
    if (localError) {
      setServerPreview(null);
      setPreviewError('');
      return undefined;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      apiRequest<{ format_template: string; preview_sample: string }>('/workspaces/' + wsId + '/templates/preview', {
        method: 'POST',
        body: { year: yearNumber, blocks: cleanBlocks, sample_number: sampleNumber },
      }).then((res) => {
        if (!cancelled) {
          setServerPreview(res);
          setPreviewError('');
        }
      }).catch((err) => {
        if (!cancelled) {
          setPreviewError(err instanceof ApiError ? err.message : '预览校验失败');
        }
      });
    }, 350);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [canManage, wsId, localError, cleanBlocks, yearNumber, sampleNumber]);

  if (!canManage) {
    return <AlertBox kind="info">模板构建器仅供工作区管理员或超级管理员使用。你可以返回模板列表查看格式说明。</AlertBox>;
  }

  const syncYearBlocks = (nextYearText: string) => {
    setYearText(nextYearText);
    const y = Number(nextYearText);
    setBlocks((prev) => prev.map((b) => b.type === 'year' ? { ...b, value: y } : b));
  };

  const addBlock = (type: BlockType, insertIndex?: number) => {
    if (locked) {
      toast('info', '该模板格式已锁定，请使用克隆功能创建新版本');
      return;
    }
    if (type === 'number' && blocks.some((b) => b.type === 'number')) {
      toast('error', '每个模板只能包含 1 个“文号”块，不能重复添加');
      return;
    }
    if (type === 'year' && blocks.some((b) => b.type === 'year')) {
      toast('error', '每个模板只能包含 1 个“年份”块，不能重复添加');
      return;
    }
    const nb: CanvasBlock = type === 'text' ? { uid: makeUUID(), type, value: '发文' } : type === 'year' ? { uid: makeUUID(), type, value: yearNumber || currentYear } : { uid: makeUUID(), type };
    setBlocks((prev) => {
      const next = [...prev];
      const idx = insertIndex === undefined ? next.length : Math.max(0, Math.min(insertIndex, next.length));
      next.splice(idx, 0, nb);
      return next;
    });
    setSelectedUid(nb.uid);
    setError('');
  };

  const moveBlock = (index: number, delta: number) => {
    if (locked) return;
    const target = index + delta;
    if (target < 0 || target >= blocks.length) return;
    setBlocks((prev) => arrayMove(prev, index, target));
  };

  const removeBlock = (uid: string) => {
    if (locked) return;
    setBlocks((prev) => prev.filter((b) => b.uid !== uid));
  };

  const applyPreset = (kind: 'wen' | 'han' | 'ban') => {
    if (locked) return;
    const y = yearNumber || currentYear;
    const textBefore = kind === 'wen' ? '政发〔' : kind === 'han' ? '政函〔' : '办发〔';
    const after = '〕';
    const next: CanvasBlock[] = [
      { uid: makeUUID(), type: 'text', value: textBefore },
      { uid: makeUUID(), type: 'year', value: y },
      { uid: makeUUID(), type: 'text', value: after },
      { uid: makeUUID(), type: 'number' },
      ...(kind === 'ban' ? [] : [{ uid: makeUUID(), type: 'text' as const, value: '号' }]),
    ];
    setBlocks(next);
  };

  const onDragStart = (event: DragStartEvent) => {
    setActiveDragId(String(event.active.id));
  };

  const onDragEnd = (event: DragEndEvent) => {
    setActiveDragId(null);
    const { active, over } = event;
    if (!over || locked) return;
    const activeData = active.data.current as { source?: string; blockType?: BlockType } | undefined;
    if (activeData?.source === 'palette' && activeData.blockType) {
      let idx: number | undefined;
      if (over.id === 'canvas-droppable') idx = blocks.length;
      else {
        const overIdx = blocks.findIndex((b) => b.uid === over.id);
        if (overIdx >= 0) idx = overIdx;
      }
      addBlock(activeData.blockType, idx);
      return;
    }
    if (over.id === 'canvas-droppable') return;
    const oldIndex = blocks.findIndex((b) => b.uid === active.id);
    const newIndex = blocks.findIndex((b) => b.uid === over.id);
    if (oldIndex >= 0 && newIndex >= 0 && oldIndex !== newIndex) {
      setBlocks((prev) => arrayMove(prev, oldIndex, newIndex));
    }
  };

  const save = async () => {
    setError('');
    if (name.trim().length < 2 || name.trim().length > 64) {
      setError('模板名称长度须为 2–64 个字符');
      return;
    }
    if (!locked) {
      const msg = validateBlocksLocal(cleanBlocks, yearNumber);
      if (msg) {
        setError(msg);
        return;
      }
      if (Number(startNumberText) < 1) {
        setError('起始号码必须是大于等于 1 的整数');
        return;
      }
    }
    setSaving(true);
    try {
      if (editId) {
        await apiRequest('/workspaces/' + wsId + '/templates/' + editId, {
          method: 'PUT',
          body: locked ? { name: name.trim() } : { name: name.trim(), year: yearNumber, blocks: cleanBlocks },
        });
        toast('success', '模板已保存');
      } else {
        await apiRequest('/workspaces/' + wsId + '/templates', {
          method: 'POST',
          body: {
            name: name.trim(), code: code.trim(), year: yearNumber, start_number: Number(startNumberText),
            blocks: cleanBlocks,
          },
        });
        toast('success', '模板创建成功');
      }
      qc.invalidateQueries();
      navigate('/templates');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '保存失败，请稍后重试');
    } finally {
      setSaving(false);
    }
  };

  if (editId && (!loadedTpl || loadedTpl.id !== editId) && sourceQ.isLoading) {
    return <Card className="p-6"><Spinner text="载入模板结构…" /></Card>;
  }
  if (editId && sourceQ.data && !sourceQ.data.items.some((t) => t.id === editId)) {
    return <AlertBox kind="error">未找到要编辑的模板，可能已被删除或编码不存在。<Link to="/templates" className="ml-2 underline">返回列表</Link></AlertBox>;
  }

  const previewText = localError ? renderBlocksPreview(cleanBlocks, yearNumber || currentYear, sampleNumber) : (serverPreview?.preview_sample || renderBlocksPreview(cleanBlocks, yearNumber || currentYear, sampleNumber));

  return (
    <div>
      <div className="flex items-center justify-between mb-2 flex-wrap">
        <div className="flex items-center">
          <Link to="/templates" className="btn btn-ghost px-2 py-1 text-xs mr-2"><ArrowLeft size={14} className="mr-1" />返回模板</Link>
          <h1 className="text-base font-semibold m-0 text-slate-900">{editId ? (locked ? '查看模板（格式已锁定）' : '编辑文号模板') : '新建文号模板'}</h1>
        </div>
        <div className="flex items-center inline-6">
          {editId && loadedTpl && <Button size="sm" variant="secondary" onClick={() => setCloneOpen(true)}><CopyPlus size={14} className="mr-1" />克隆为新模板</Button>}
          <Button size="sm" variant="primary" loading={saving} onClick={save}><Save size={14} className="mr-1" />保存模板</Button>
        </div>
      </div>

      {locked && (
        <AlertBox kind="info" className="mb-2">
          该模板已产生号码或申请记录，文号结构与年份已锁定。你仍可修改模板名称，或点击右上角「克隆为新模板」生成新年度版本。
        </AlertBox>
      )}
      {error && <AlertBox kind="error" className="mb-2">{error}</AlertBox>}

      <DndContext sensors={sensors} collisionDetection={closestCenter} onDragStart={onDragStart} onDragEnd={onDragEnd} onDragCancel={() => setActiveDragId(null)}>
        <div className="builder-grid">
          {/* 左栏：组件面板 */}
          <Card className="builder-pane">
            <div className="px-3 py-2 border-b border-slate-200 shrink-0">
              <h3 className="font-semibold text-[13px] m-0 text-slate-800">文号组件库</h3>
              <p className="text-[11px] text-slate-500 mt-0.5 mb-0">拖入画布，或点击 + 添加</p>
            </div>
            <div className="builder-scroll p-2 stack-6">
              <PaletteCard type="text" icon={<Type size={15} />} description="单位代字、括号等中文文本" onAdd={() => addBlock('text')} />
              <PaletteCard type="year" icon={<Calendar size={15} />} description="四位年份，每个模板限 1 个" onAdd={() => addBlock('year')} />
              <PaletteCard type="number" icon={<Hash size={15} />} description="递增序号，每个模板限 1 个" onAdd={() => addBlock('number')} />

              <div className="pt-2 border-t border-slate-200">
                <div className="flex items-center text-[11px] font-semibold text-slate-600 mb-1.5">
                  <Sparkles size={13} className="mr-1 text-blue-600" />示例模板（一键填充）
                </div>
                <div className="stack-4">
                  <Button size="sm" className="w-full" disabled={locked} onClick={() => applyPreset('wen')}>发文格式（带“号”字）</Button>
                  <Button size="sm" className="w-full" disabled={locked} onClick={() => applyPreset('han')}>函件格式（六角括号）</Button>
                  <Button size="sm" className="w-full" disabled={locked} onClick={() => applyPreset('ban')}>便笺编号（简洁格式）</Button>
                </div>
              </div>
              <AlertBox kind="info" className="text-[11px]">
                提示：单位代字可放自由文本；请使用中文六角括号 〔 〕，不要使用半角方括号 [ ]。
              </AlertBox>
            </div>
          </Card>

          {/* 中栏：参数与画布 */}
          <Card className="builder-pane">
            <div className="builder-config px-3 py-2 border-b border-slate-200 bg-white/70 shrink-0">
              <div className="grid-cards-3" style={{ gridTemplateColumns: 'minmax(0,2fr) minmax(0,1fr) minmax(0,1fr)', gap: 8 }}>
                <Field label="模板名称" required>
                  <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} placeholder="如：局机关发文模板" />
                </Field>
                <Field label="模板年份（4 位）" required hint="">
                  <Input type="number" min={1900} max={9999} value={yearText} disabled={locked} onChange={(e) => syncYearBlocks(e.target.value)} />
                </Field>
                <Field label="起始号码">
                  <Input type="number" min={1} value={startNumberText} disabled={editId !== ''} onChange={(e) => setStartNumberText(e.target.value)} title={editId ? '起始号码在创建后固定' : ''} />
                </Field>
              </div>
              {!editId && (
                <div className="mt-1.5 flex items-center text-xs text-slate-500">
                  <span className="mr-2 shrink-0 whitespace-nowrap">模板编码（选填）：</span>
                  <input className="input-base px-2 py-1 text-xs shrink-0" style={{ width: 240 }} value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} placeholder="留空自动生成，如 ZFA-XXXX" maxLength={40} />
                </div>
              )}
            </div>

            <div className="builder-scroll p-2.5 bg-slate-50/40" ref={setDropRef}>
              <div
                className={'rounded-lg border border-dashed p-2.5 transition-colors ' + (isOver && activeDragId?.indexOf('palette-') === 0 ? 'border-blue-400 bg-blue-50/60' : 'border-slate-200')}
                style={{ minHeight: '100%' }}
              >
                <SortableContext items={blocks.map((b) => b.uid)} strategy={verticalListSortingStrategy}>
                  <div className="stack-6">
                    {blocks.map((b, idx) => (
                      <SortableNode
                        key={b.uid}
                        block={b}
                        index={idx}
                        total={blocks.length}
                        locked={locked}
                        selected={selectedUid === b.uid}
                        onSelect={setSelectedUid}
                        onChangeText={(uid, val) => setBlocks((prev) => prev.map((it) => it.uid === uid ? { ...it, value: val } : it))}
                        onMove={moveBlock}
                        onRemove={removeBlock}
                      />
                    ))}
                  </div>
                </SortableContext>
                {blocks.length === 0 && (
                  <div className="py-10 text-center text-sm text-slate-400">画布为空，请从左侧拖入或点击添加组件</div>
                )}
              </div>
            </div>

            <div className="px-3 py-2 border-t border-slate-200 bg-white/90 shrink-0 text-xs flex items-center justify-between">
              <span className="text-slate-500">共 {blocks.length} 个节点 · 状态：{status === 'active' ? '启用中' : '已停用'}</span>
              {localError ? <span className="text-red-600 font-medium">{localError}</span> : <span className="text-green-700 font-medium">✓ 结构校验通过</span>}
            </div>
          </Card>

          {/* 右栏：预览与校验 */}
          <Card className="builder-pane builder-preview-col">
            <div className="px-3 py-2 border-b border-slate-200 shrink-0">
              <h3 className="font-semibold text-[13px] m-0 text-slate-800">实时预览与校验</h3>
              <p className="text-[11px] text-slate-500 mt-0.5 mb-0">样例序号仅用于查看渲染效果</p>
            </div>
            <div className="builder-scroll p-2.5 stack-8">
              <div className="rounded-lg bg-white border border-blue-100 shadow-sm p-3">
                <div className="flex items-center justify-between mb-1.5">
                  <Badge tone="blue">文号预览</Badge>
                  <label className="text-xs text-slate-500 flex items-center">
                    序号
                    <input type="number" min={1} max={999999} value={sampleNumber} onChange={(e) => setSampleNumber(Math.max(1, Number(e.target.value) || 1))} className="ml-1.5 w-16 rounded border border-slate-300 px-1.5 py-0.5 text-xs" />
                  </label>
                </div>
                <div className="text-lg font-bold text-slate-900 leading-relaxed break-all py-1.5">{previewText}</div>
                <div className="text-[11px] text-slate-400 mt-1">示例展示，最终以提交时分配的真实序号为准</div>
              </div>

              <Field label="选中节点快速编辑">
                {(() => {
                  const sel = blocks.find((b) => b.uid === selectedUid);
                  if (!sel || sel.type !== 'text') return <p className="text-xs text-slate-500 m-0">点击中间画布中的自由文本节点即可在此修改；也可直接在节点内输入。</p>;
                  return <Input value={String(sel.value || '')} disabled={locked} maxLength={100} onChange={(e) => setBlocks((prev) => prev.map((it) => it.uid === sel.uid ? { ...it, value: e.target.value } : it))} />;
                })()}
              </Field>

              <div className="rounded-lg border border-slate-200 bg-slate-50/80 p-2.5 stack-4 text-xs">
                <div className="font-semibold text-slate-700">实时规则检查</div>
                <div className={cleanBlocks.filter((b) => b.type === 'number').length === 1 ? 'text-green-700' : 'text-red-600'}>• 文号块恰好 1 个</div>
                <div className={cleanBlocks.filter((b) => b.type === 'year').length === 1 && !localError ? 'text-green-700' : 'text-slate-500'}>• 四位年份块恰好 1 个且与年份一致</div>
                <div className="text-slate-500">• 相邻自由文本在保存时自动合并</div>
              </div>

              {previewError && <AlertBox kind="error">{previewError}</AlertBox>}

              {serverPreview && (
                <details className="text-xs text-slate-600">
                  <summary className="cursor-pointer font-medium text-slate-700">查看内部格式参数（仅管理员可见）</summary>
                  <pre className="code-box mt-2">{serverPreview.format_template}</pre>
                </details>
              )}
            </div>
          </Card>
        </div>

        <DragOverlay dropAnimation={null}>
          {activeDragId ? (
            <div className="node-block node-block-dragging px-4 py-2.5 text-sm font-medium text-slate-800 w-60">
              {activeDragId.indexOf('palette-') === 0
                ? '正在添加：' + paletteLabel(activeDragId.slice(8) as BlockType)
                : '正在移动文号组件…'}
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>

      <CloneTemplateModal
        template={loadedTpl}
        workspaceId={wsId}
        open={cloneOpen}
        onClose={() => setCloneOpen(false)}
        onCloned={(newId) => {
          setCloneOpen(false);
          qc.invalidateQueries();
          navigate('/templates/builder?edit=' + newId);
        }}
      />
    </div>
  );
}

import { FormEvent, useEffect, useState } from 'react';
import { apiRequest, ApiError } from '../api/client';
import type { TemplateItem } from '../types';
import { AlertBox, Button, Field, Input, Modal, useToast } from './ui';

export function CloneTemplateModal({ template, workspaceId, open, onClose, onCloned }: {
  template: TemplateItem | null;
  workspaceId: string;
  open: boolean;
  onClose: () => void;
  onCloned: (newId: string) => void;
}) {
  const { toast } = useToast();
  const [targetYear, setTargetYear] = useState('');
  const [startNumber, setStartNumber] = useState('1');
  const [name, setName] = useState('');
  const [disableSource, setDisableSource] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (template && open) {
      setTargetYear(String(template.year + 1));
      setStartNumber('1');
      setName('');
      setDisableSource(false);
      setError('');
    }
  }, [template, open]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!template) return;
    setError('');
    setLoading(true);
    try {
      const res = await apiRequest<{ id: string }>('/workspaces/' + workspaceId + '/templates/' + template.id + '/clone', {
        method: 'POST',
        body: {
          target_year: Number(targetYear),
          start_number: Number(startNumber),
          name: name.trim(),
          disable_source: disableSource,
        },
      });
      toast('success', '模板已克隆成功，可以开始新的分配');
      onCloned(res.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '克隆模板失败');
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal open={open} title="克隆年度模板" subtitle={template ? '源模板：' + template.name + '（' + template.year + ' 年）' : ''} onClose={onClose} width={520}
      footer={
        <>
          <Button onClick={onClose} disabled={loading}>取消</Button>
          <Button variant="primary" loading={loading} onClick={() => { document.getElementById('clone-submit-btn')?.click(); }}>创建克隆模板</Button>
        </>
      }>
      <form id="clone-form" onSubmit={submit} className="stack-14">
        <button id="clone-submit-btn" type="submit" className="hidden" aria-hidden="true" tabIndex={-1} />
        {error && <AlertBox kind="error">{error}</AlertBox>}
        <div className="grid-cards-2">
          <Field label="目标年份" required hint="自动替换原模板中的年份块">
            <Input type="number" min={1900} max={9999} value={targetYear} onChange={(e) => setTargetYear(e.target.value)} required />
          </Field>
          <Field label="新序列起始号码" required>
            <Input type="number" min={1} value={startNumber} onChange={(e) => setStartNumber(e.target.value)} required />
          </Field>
        </div>
        <Field label="新模板名称（选填）" hint="留空则自动替换名称中的年份；若名称无年份则追加目标年份">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={template ? template.name.replace(String(template.year), String(targetYear)) : ''} maxLength={64} />
        </Field>
        <label className="flex items-center text-sm text-slate-700 cursor-pointer select-none">
          <input type="checkbox" className="mr-2 h-4 w-4" checked={disableSource} onChange={(e) => setDisableSource(e.target.checked)} />
          创建后立即停用旧模板（不影响旧模板已产生的待审核申请）
        </label>
        <p className="text-xs text-slate-500 m-0">提示：若目标年份下已经存在完全相同的文号渲染格式，系统会拒绝创建并提示重复。</p>
      </form>
    </Modal>
  );
}

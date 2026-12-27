import type { TemplateBlock } from '../types';

export function renderBlocksPreview(blocks: TemplateBlock[], year: number, number: number): string {
  let out = '';
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i];
    if (b.type === 'text') out += String(b.value || '');
    else if (b.type === 'year') out += String(b.value || year);
    else if (b.type === 'number') out += String(number);
  }
  return out;
}

export function blocksToFormatString(blocks: TemplateBlock[]): string {
  let out = '';
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i];
    if (b.type === 'text') out += String(b.value || '');
    else if (b.type === 'year') out += '[YEAR:' + String(b.value || '') + ']';
    else if (b.type === 'number') out += '[x]';
  }
  return out;
}

export function validateBlocksLocal(blocks: TemplateBlock[], year: number): string {
  let numCount = 0;
  let yearCount = 0;
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i];
    if (b.type === 'text') {
      const s = String(b.value || '');
      if (!s.trim()) return '第 ' + (i + 1) + ' 个自由文本节点为空或只有空格，请填写文字或删除';
      if (s.indexOf('[') >= 0 || s.indexOf(']') >= 0) return '自由文本不能包含半角方括号 [ 或 ]，可使用中文括号 〔〕【】';
      if (Array.from(s).length > 100) return '单个自由文本节点不能超过 100 个字符';
      if (/[\x00-\x1f]/.test(s)) return '自由文本不能包含换行或控制字符';
    } else if (b.type === 'number') {
      numCount += 1;
    } else if (b.type === 'year') {
      yearCount += 1;
      const y = Number(b.value);
      if (y < 1900 || y > 9999 || Math.floor(y) !== y) return '年份节点值必须是 1900–9999 的整数';
    }
  }
  if (numCount !== 1) return '模板必须恰好包含 1 个“文号”节点（当前 ' + numCount + ' 个）';
  if (yearCount !== 1) return '模板必须包含恰好 1 个“年份”节点（当前 ' + yearCount + ' 个）';
  const yBlock = blocks.find((b) => b.type === 'year');
  if (yBlock && Number(yBlock.value) !== year) return '年份节点值必须与模板年份一致（当前年份 ' + year + '）';
  return '';
}

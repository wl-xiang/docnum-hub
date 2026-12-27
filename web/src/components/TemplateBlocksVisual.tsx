import type { TemplateBlock } from '../types';
import { Badge } from './ui';

export function TemplateBlocksVisual({ blocks }: { blocks: TemplateBlock[] }) {
  return (
    <div className="flex flex-wrap items-center inline-6 wrap-spaced">
      {blocks.map((b, idx) => {
        if (b.type === 'text') {
          return <span key={idx} className="px-2 py-0.5 rounded bg-slate-100 text-slate-700 text-sm border border-slate-200">{String(b.value || '')}</span>;
        }
        if (b.type === 'year') {
          return <Badge key={idx} tone="blue">年份 {String(b.value)}</Badge>;
        }
        return <Badge key={idx} tone="green">文号</Badge>;
      })}
    </div>
  );
}

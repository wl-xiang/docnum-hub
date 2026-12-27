import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  AlertCircle, Check, CheckCircle2, ChevronLeft, ChevronRight, Copy, Info, Loader2, X, XCircle,
} from 'lucide-react';
import { copyText } from '../../api/client';
import type { AppStatus } from '../../types';

export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'danger-soft';

export function Button(props: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant;
  size?: 'sm' | 'md' | 'lg';
  loading?: boolean;
  children?: React.ReactNode;
}) {
  const { variant = 'secondary', size = 'md', loading = false, className, children, disabled, ...rest } = props;
  const sizeCls = size === 'sm' ? 'px-2.5 py-1 text-xs' : size === 'lg' ? 'px-5 py-2.5 text-[15px]' : 'px-3.5 py-2 text-sm';
  const variantCls = {
    primary: 'btn-primary',
    secondary: 'btn-secondary',
    ghost: 'btn-ghost',
    danger: 'btn-danger',
    'danger-soft': 'btn-danger-soft',
  }[variant];
  return (
    <button type={rest.type || 'button'} className={cn('btn', variantCls, sizeCls, className)} disabled={disabled || loading} {...rest}>
      {loading && <Loader2 size={15} className="mr-1.5 animate-spin" />}
      {children}
    </button>
  );
}

export const Input = React.forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(function Input(props, ref) {
  return <input ref={ref} {...props} className={cn('input-base px-3 py-2', props.className)} />;
});

export function Select(props: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...props} className={cn('input-base px-3 py-2', props.className)} />;
}

export function Textarea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...props} className={cn('input-base px-3 py-2', props.className)} />;
}

export function Field({ label, hint, required, children, error }: {
  label: string; hint?: string; required?: boolean; children: React.ReactNode; error?: string;
}) {
  return (
    <div>
      <label className="form-label">
        {label}{required && <span className="text-red-600 ml-1">*</span>}
      </label>
      {children}
      {hint && <p className="mt-1 text-xs text-slate-500">{hint}</p>}
      {error && <p className="mt-1 text-xs text-red-600">{error}</p>}
    </div>
  );
}

export function Card({ children, className, solid = false }: { children: React.ReactNode; className?: string; solid?: boolean }) {
  return <div className={cn(solid ? 'rounded-card bg-white border border-slate-200 shadow-card' : 'glass-surface', className)}>{children}</div>;
}

export function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: string; actions?: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between mb-5">
      <div>
        <h1 className="text-[22px] font-semibold text-slate-900 m-0 leading-tight">{title}</h1>
        {subtitle && <p className="mt-1.5 text-sm text-slate-500 m-0">{subtitle}</p>}
      </div>
      {actions && <div className="flex items-center inline-8 shrink-0">{actions}</div>}
    </div>
  );
}

const appStatusMeta: Record<string, { label: string; fg: string; bg: string }> = {
  pending: { label: '待审核', fg: '#92400e', bg: '#fef3c7' },
  approved: { label: '已通过', fg: '#166534', bg: '#dcfce7' },
  rejected: { label: '已驳回', fg: '#b91c1c', bg: '#fee2e2' },
  cancelled: { label: '已取消', fg: '#475569', bg: '#e2e8f0' },
  voided: { label: '已作废', fg: '#9f1239', bg: '#ffe4e6' },
  active: { label: '启用中', fg: '#166534', bg: '#dcfce7' },
  disabled: { label: '已停用', fg: '#475569', bg: '#e2e8f0' },
  available: { label: '可用', fg: '#166534', bg: '#dcfce7' },
  reserved: { label: '待审核占用', fg: '#92400e', bg: '#fef3c7' },
  allocated: { label: '已分配', fg: '#1d4ed8', bg: '#dbeafe' },
  blocked: { label: '安全屏蔽', fg: '#6b21a8', bg: '#f3e8ff' },
  succeeded: { label: '已完成', fg: '#166534', bg: '#dcfce7' },
  failed: { label: '失败', fg: '#b91c1c', bg: '#fee2e2' },
  running: { label: '生成中', fg: '#1d4ed8', bg: '#dbeafe' },
};

export function StatusBadge({ status }: { status: AppStatus | string }) {
  const meta = appStatusMeta[status] || { label: status, fg: '#334155', bg: '#f1f5f9' };
  return <span className="badge" style={{ color: meta.fg, backgroundColor: meta.bg }}>{meta.label}</span>;
}

export function Badge({ children, tone = 'slate' }: { children: React.ReactNode; tone?: 'slate' | 'blue' | 'green' | 'amber' | 'red' }) {
  const styles = {
    slate: { color: '#475569', backgroundColor: '#f1f5f9' },
    blue: { color: '#1d4ed8', backgroundColor: '#dbeafe' },
    green: { color: '#166534', backgroundColor: '#dcfce7' },
    amber: { color: '#92400e', backgroundColor: '#fef3c7' },
    red: { color: '#b91c1c', backgroundColor: '#fee2e2' },
  }[tone];
  return <span className="badge" style={styles}>{children}</span>;
}

export function Spinner({ text = '加载中…' }: { text?: string }) {
  return (
    <div className="flex items-center justify-center py-10 text-slate-500 text-sm">
      <Loader2 size={18} className="mr-2 animate-spin text-blue-600" />{text}
    </div>
  );
}

export function EmptyState({ title, description, action }: { title: string; description?: string; action?: React.ReactNode }) {
  return (
    <div className="py-12 text-center">
      <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-full bg-blue-50 text-blue-600">
        <Info size={20} />
      </div>
      <p className="font-medium text-slate-700 m-0">{title}</p>
      {description && <p className="mt-1.5 text-sm text-slate-500 m-0">{description}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export function AlertBox({ kind = 'error', children, className }: { kind?: 'error' | 'info' | 'success'; children: React.ReactNode; className?: string }) {
  const style = kind === 'error'
    ? { backgroundColor: '#fef2f2', borderColor: '#fecaca', color: '#b91c1c' }
    : kind === 'success'
      ? { backgroundColor: '#f0fdf4', borderColor: '#bbf7d0', color: '#166534' }
      : { backgroundColor: '#eff6ff', borderColor: '#bfdbfe', color: '#1e40af' };
  return (
    <div className={cn('rounded-lg border px-3.5 py-2.5 text-sm flex items-start', className)} style={style}>
      <div className="mt-0.5 mr-2 shrink-0">
        {kind === 'error' ? <AlertCircle size={16} /> : kind === 'success' ? <CheckCircle2 size={16} /> : <Info size={16} />}
      </div>
      <div className="flex-1">{children}</div>
    </div>
  );
}

export function Modal({ open, title, subtitle, onClose, children, footer, width = 560, closeOnBackdrop = true }: {
  open: boolean;
  title: string;
  subtitle?: string;
  onClose: () => void;
  children?: React.ReactNode;
  footer?: React.ReactNode;
  width?: number;
  closeOnBackdrop?: boolean;
}) {
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const previousFocus = useRef<Element | null>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return undefined;
    previousFocus.current = document.activeElement;
    const timer = window.setTimeout(() => {
      const el = dialogRef.current;
      if (el) {
        const focusable = el.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex="0"]');
        if (focusable.length > 0) focusable[0].focus();
        else el.focus();
      }
    }, 20);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onCloseRef.current();
      } else if (e.key === 'Tab' && dialogRef.current) {
        const focusables = dialogRef.current.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex="0"]');
        if (focusables.length === 0) {
          e.preventDefault();
          return;
        }
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      }
    };
    document.addEventListener('keydown', onKey);
    const oldOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('keydown', onKey);
      document.body.style.overflow = oldOverflow;
      const prev = previousFocus.current;
      if (prev && prev instanceof HTMLElement) prev.focus();
    };
  }, [open]);

  if (!open) return null;
  return createPortal(
    <div
      className="modal-backdrop-wrap dialog-backdrop flex items-start justify-center"
      onMouseDown={(e) => {
        if (closeOnBackdrop && e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        className="overlay-surface flex flex-col max-h-[calc(100vh-96px)]"
        style={{ width, maxWidth: '100%' }}
      >
        <div className="flex items-start justify-between px-6 pt-5 pb-4 border-b border-slate-200 shrink-0">
          <div>
            <h3 className="text-base font-semibold text-slate-900 m-0">{title}</h3>
            {subtitle && <p className="text-xs text-slate-500 mt-1 mb-0">{subtitle}</p>}
          </div>
          <button type="button" onClick={onClose} className="btn btn-ghost p-1 rounded-md" aria-label="关闭弹窗">
            <X size={18} />
          </button>
        </div>
        <div className="px-6 py-5 overflow-y-auto">{children}</div>
        {footer && <div className="px-6 py-3.5 border-t border-slate-200 flex justify-end inline-8 shrink-0">{footer}</div>}
      </div>
    </div>,
    document.body,
  );
}

export function ConfirmModal({ open, title, description, confirmText = '确认', danger = false, requireReason = false, reasonLabel = '操作原因', reasonPlaceholder, loading = false, onClose, onConfirm }: {
  open: boolean;
  title: string;
  description: string;
  confirmText?: string;
  danger?: boolean;
  requireReason?: boolean;
  reasonLabel?: string;
  reasonPlaceholder?: string;
  loading?: boolean;
  onClose: () => void;
  onConfirm: (reason: string) => void;
}) {
  const [reason, setReason] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    if (open) {
      setReason('');
      setError('');
    }
  }, [open]);
  return (
    <Modal
      open={open}
      title={title}
      onClose={onClose}
      width={500}
      footer={
        <>
          <Button onClick={onClose} disabled={loading}>取消</Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            loading={loading}
            onClick={() => {
              if (requireReason && !reason.trim()) {
                setError('请填写' + reasonLabel + '（不能为空）');
                return;
              }
              onConfirm(reason.trim());
            }}
          >
            {confirmText}
          </Button>
        </>
      }
    >
      <div className="stack-12">
        <p className="text-sm text-slate-600 m-0 leading-relaxed">{description}</p>
        {requireReason && (
          <Field label={reasonLabel} required error={error} hint="最多 500 个字符，将记录到审计日志">
            <Textarea rows={3} value={reason} onChange={(e) => { setReason(e.target.value); setError(''); }} placeholder={reasonPlaceholder} maxLength={500} />
          </Field>
        )}
      </div>
    </Modal>
  );
}

export function Pagination({ page, pageSize, total, onChange }: { page: number; pageSize: number; total: number; onChange: (page: number) => void }) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  return (
    <div className="flex items-center justify-between px-4 py-3 text-xs text-slate-500 border-t border-slate-200">
      <span>共 {total} 条记录，第 {page} / {pages} 页</span>
      <div className="flex items-center inline-8">
        <Button size="sm" disabled={page <= 1} onClick={() => onChange(page - 1)}>
          <ChevronLeft size={14} className="mr-0.5" />上一页
        </Button>
        <Button size="sm" disabled={page >= pages} onClick={() => onChange(page + 1)}>
          下一页<ChevronRight size={14} className="ml-0.5" />
        </Button>
      </div>
    </div>
  );
}

export function CopyButton({ text, label = '复制', size = 'sm' }: { text: string; label?: string; size?: 'sm' | 'md' }) {
  const [copied, setCopied] = useState(false);
  const onCopy = async () => {
    const ok = await copyText(text);
    if (ok) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    }
  };
  return (
    <Button variant="ghost" size={size} onClick={onCopy} title="复制到剪贴板">
      {copied ? <Check size={14} className="mr-1 text-green-600" /> : <Copy size={14} className="mr-1" />}
      {copied ? '已复制' : label}
    </Button>
  );
}

export function PasswordHintList({ value }: { value: string }) {
  const byteLen = new Blob([value]).size;
  const lenOk = byteLen >= 10 && byteLen <= 72;
  const hasLetter = /[A-Za-z]/.test(value);
  const hasOther = /[0-9\W]/.test(value);
  const items = [
    { ok: lenOk, text: '长度为 10–72 字节（当前 ' + byteLen + '）' },
    { ok: hasLetter, text: '包含英文字母' },
    { ok: hasOther, text: '包含数字或特殊符号' },
  ];
  return (
    <ul className="list-none p-0 m-0 stack-6 text-xs">
      {items.map((it) => (
        <li key={it.text} className={cn('flex items-center', it.ok ? 'text-green-700' : 'text-slate-500')}>
          <Check size={13} className={cn('mr-1.5', it.ok ? 'opacity-100' : 'opacity-35')} />{it.text}
        </li>
      ))}
    </ul>
  );
}

type ToastKind = 'success' | 'error' | 'info';
interface ToastItem { id: number; kind: ToastKind; text: string }
interface ToastContextValue { toast: (kind: ToastKind, text: string) => void }

const ToastContext = createContext<ToastContextValue>({ toast: () => {} });

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const counter = useRef(1);
  const toast = useCallback((kind: ToastKind, text: string) => {
    const id = counter.current++;
    setItems((prev) => [...prev.slice(-4), { id, kind, text }]);
    window.setTimeout(() => {
      setItems((prev) => prev.filter((it) => it.id !== id));
    }, kind === 'error' ? 6000 : 3800);
  }, []);
  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      {createPortal(
        <div className="fixed right-5 top-20 z-[1200] w-[360px] max-w-[calc(100vw-40px)] stack-10" aria-live="polite">
          {items.map((it) => (
            <div key={it.id} className="overlay-surface px-4 py-3 flex items-start">
              <div className="mt-0.5 mr-2.5 shrink-0">
                {it.kind === 'success' ? <CheckCircle2 size={17} className="text-green-600" /> : it.kind === 'error' ? <XCircle size={17} className="text-red-600" /> : <Info size={17} className="text-blue-600" />}
              </div>
              <div className="flex-1 text-sm text-slate-800 leading-snug">{it.text}</div>
              <button type="button" className="ml-2 text-slate-400 hover:text-slate-600 bg-transparent border-0 cursor-pointer p-0" onClick={() => setItems((prev) => prev.filter((x) => x.id !== it.id))} aria-label="关闭提示">
                <X size={15} />
              </button>
            </div>
          ))}
        </div>,
        document.body,
      )}
    </ToastContext.Provider>
  );
}

export function useToast() {
  return useContext(ToastContext);
}

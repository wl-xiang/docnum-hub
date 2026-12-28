import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  AlertCircle, Check, CheckCircle2, ChevronDown, ChevronLeft, ChevronRight, Copy, Info, Loader2, X, XCircle,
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

type SelectOptionItem = { value: string; label: string; disabled: boolean };

function optionNodeText(node: React.ReactNode): string {
  if (node === null || node === undefined || typeof node === 'boolean') return '';
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  if (Array.isArray(node)) return node.map(optionNodeText).join('');
  return '';
}

function collectSelectOptions(children: React.ReactNode): SelectOptionItem[] {
  const out: SelectOptionItem[] = [];
  React.Children.forEach(children, (child) => {
    if (!React.isValidElement(child)) return;
    const el = child as React.ReactElement<{ value?: string | number; disabled?: boolean; children?: React.ReactNode }>;
    if (el.type === React.Fragment) {
      out.push(...collectSelectOptions(el.props.children));
      return;
    }
    if (el.type === 'option') {
      const label = optionNodeText(el.props.children);
      out.push({
        value: el.props.value !== undefined ? String(el.props.value) : label,
        label,
        disabled: Boolean(el.props.disabled),
      });
    }
  });
  return out;
}

function useSelectPopover(open: boolean, triggerRef: React.RefObject<HTMLButtonElement | null>, menuRef: React.RefObject<HTMLDivElement | null>, updatePosition: () => void, onClose: () => void) {
  useEffect(() => {
    if (!open) return undefined;
    const onDocMouseDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (triggerRef.current && triggerRef.current.contains(target)) return;
      if (menuRef.current && menuRef.current.contains(target)) return;
      onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    const onViewportChange = (e: Event) => {
      const target = e.target as Node | null;
      if (target && menuRef.current && menuRef.current.contains(target)) return;
      updatePosition();
    };
    document.addEventListener('mousedown', onDocMouseDown, true);
    document.addEventListener('keydown', onKey);
    window.addEventListener('resize', onViewportChange);
    window.addEventListener('scroll', onViewportChange, true);
    return () => {
      document.removeEventListener('mousedown', onDocMouseDown, true);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', onViewportChange);
      window.removeEventListener('scroll', onViewportChange, true);
    };
  }, [open, triggerRef, menuRef, updatePosition, onClose]);
}

function popoverPosition(trigger: HTMLButtonElement | null, itemCount: number): React.CSSProperties {
  if (!trigger) return {};
  const rect = trigger.getBoundingClientRect();
  const vw = window.innerWidth || document.documentElement.clientWidth;
  const vh = window.innerHeight || document.documentElement.clientHeight;
  const width = Math.min(Math.max(rect.width, 190), vw - 16);
  const estHeight = Math.min(itemCount * 38 + 12, 300);
  const openUp = vh - rect.bottom < estHeight + 12 && rect.top > estHeight + 12;
  let left = rect.left;
  if (left + width > vw - 8) left = vw - width - 8;
  if (left < 8) left = 8;
  let top = openUp ? rect.top - estHeight - 6 : rect.bottom + 6;
  if (top < 8) top = 8;
  if (top + estHeight > vh - 8) top = Math.max(8, vh - estHeight - 8);
  return { position: 'fixed', left, top, width, maxHeight: 300, zIndex: 1300 };
}

export type SelectProps = {
  value?: string | number;
  onChange?: (e: React.ChangeEvent<HTMLSelectElement>) => void;
  children?: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
  disabled?: boolean;
  compact?: boolean;
  placeholder?: string;
  required?: boolean;
  id?: string;
  title?: string;
  'aria-label'?: string;
};

export function Select(props: SelectProps) {
  const { value, onChange, children, className, style, disabled, placeholder, compact, id, required, title } = props;
  const ariaLabel = props['aria-label'];
  const options = collectSelectOptions(children);
  const strValue = value !== undefined && value !== null ? String(value) : '';
  const selected = options.find((o) => o.value === strValue) || null;
  const [open, setOpen] = useState(false);
  const [highlight, setHighlight] = useState(-1);
  const [menuStyle, setMenuStyle] = useState<React.CSSProperties>({});
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);

  const updatePosition = useCallback(() => {
    setMenuStyle(popoverPosition(triggerRef.current, options.length));
  }, [options.length]);
  const close = useCallback(() => setOpen(false), []);
  useSelectPopover(open, triggerRef, menuRef, updatePosition, close);

  useEffect(() => {
    if (!open) return;
    const active = menuRef.current?.querySelector('[data-active="true"]') as HTMLElement | null;
    if (active && active.scrollIntoView) active.scrollIntoView({ block: 'nearest' });
  }, [open, highlight]);

  const openMenu = () => {
    if (disabled) return;
    const idx = options.findIndex((o) => o.value === strValue);
    setHighlight(idx >= 0 ? idx : options.findIndex((o) => !o.disabled));
    updatePosition();
    setOpen(true);
  };
  const choose = (opt: SelectOptionItem) => {
    if (opt.disabled) return;
    setOpen(false);
    if (opt.value !== strValue && onChange) {
      onChange({ target: { value: opt.value } } as React.ChangeEvent<HTMLSelectElement>);
    }
    if (triggerRef.current) triggerRef.current.focus();
  };
  const moveHighlight = (dir: number) => {
    if (!options.length) return;
    let i = highlight;
    for (let step = 0; step < options.length; step++) {
      i = (i + dir + options.length) % options.length;
      if (!options[i].disabled) {
        setHighlight(i);
        return;
      }
    }
  };
  const onKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!open) {
        openMenu();
        return;
      }
      moveHighlight(e.key === 'ArrowDown' ? 1 : -1);
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      if (!open) openMenu();
      else if (highlight >= 0 && options[highlight]) choose(options[highlight]);
    } else if (e.key === 'Escape' || e.key === 'Tab') {
      setOpen(false);
    }
  };

  const hasWidthClass = /\bw-/.test(className || '');
  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        id={id}
        disabled={disabled}
        title={title}
        aria-label={ariaLabel}
        aria-required={required ? true : undefined}
        className={cn('select-trigger', compact ? 'select-trigger-compact px-2.5 text-sm' : 'px-3 py-2', hasWidthClass ? '' : 'w-full', disabled ? 'is-disabled' : '', open ? 'is-open' : '', className)}
        style={style}
        onClick={() => (open ? setOpen(false) : openMenu())}
        onKeyDown={onKeyDown}
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <span className={cn('select-trigger-label', selected ? '' : 'is-placeholder')}>{selected ? selected.label : (placeholder || '请选择')}</span>
        <ChevronDown size={16} className="select-trigger-arrow" />
      </button>
      {open && createPortal(
        <div ref={menuRef} className="select-menu" style={menuStyle} role="listbox">
          {options.length === 0 ? (
            <div className="select-empty">暂无可选项</div>
          ) : options.map((opt, idx) => (
            <button
              key={opt.value + '-' + idx}
              type="button"
              role="option"
              aria-selected={opt.value === strValue}
              disabled={opt.disabled}
              data-active={idx === highlight ? 'true' : undefined}
              className={cn('select-option', opt.value === strValue ? 'is-selected' : '', idx === highlight ? 'is-active' : '', opt.disabled ? 'is-disabled' : '')}
              onMouseEnter={() => { if (!opt.disabled) setHighlight(idx); }}
              onClick={() => choose(opt)}
            >
              <span className="select-option-label">{opt.label}</span>
              {opt.value === strValue && <Check size={15} className="select-option-tick" />}
            </button>
          ))}
        </div>,
        document.body,
      )}
    </>
  );
}

export function MultiSelect({ options, value, onChange, placeholder = '请选择', disabled = false, className, compact = false, 'aria-label': ariaLabel }: {
  options: Array<{ value: string; label: string; disabled?: boolean }>;
  value: string[];
  onChange: (values: string[]) => void;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
  compact?: boolean;
  'aria-label'?: string;
}) {
  const [open, setOpen] = useState(false);
  const [menuStyle, setMenuStyle] = useState<React.CSSProperties>({});
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);

  const updatePosition = useCallback(() => {
    setMenuStyle(popoverPosition(triggerRef.current, Math.min(options.length, 8)));
  }, [options.length]);
  const close = useCallback(() => setOpen(false), []);
  useSelectPopover(open, triggerRef, menuRef, updatePosition, close);

  const toggle = (val: string, checked: boolean) => {
    if (checked) onChange(value.indexOf(val) >= 0 ? value : value.concat(val));
    else onChange(value.filter((v) => v !== val));
  };
  const selectedLabels = options.filter((o) => value.indexOf(o.value) >= 0).map((o) => o.label).join('、');
  const hasWidthClass = /\bw-/.test(className || '');
  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        title={selectedLabels || undefined}
        className={cn('select-trigger', compact ? 'select-trigger-compact px-2.5 text-sm' : 'px-3 py-2', hasWidthClass ? '' : 'w-full', disabled ? 'is-disabled' : '', open ? 'is-open' : '', className)}
        onClick={() => {
          if (open) setOpen(false);
          else {
            updatePosition();
            setOpen(true);
          }
        }}
      >
        <span className={cn('select-trigger-label', value.length === 0 ? 'is-placeholder' : '')}>
          {value.length === 0 ? placeholder : '已选 ' + value.length + ' 项：' + selectedLabels}
        </span>
        <ChevronDown size={16} className="select-trigger-arrow" />
      </button>
      {open && createPortal(
        <div ref={menuRef} className="select-menu select-menu-multi" style={menuStyle} role="listbox" aria-multiselectable="true">
          {options.length === 0 ? (
            <div className="select-empty">暂无可选项</div>
          ) : options.map((opt) => {
            const checked = value.indexOf(opt.value) >= 0;
            return (
              <div key={opt.value} role="option" aria-selected={checked} className={cn('select-option select-option-multi', (opt.disabled || disabled) ? 'is-disabled' : '')}>
                <Checkbox className="w-full" checked={checked} disabled={Boolean(opt.disabled) || disabled} onChange={(v) => toggle(opt.value, v)}>
                  {opt.label}
                </Checkbox>
              </div>
            );
          })}
        </div>,
        document.body,
      )}
    </>
  );
}

export function Checkbox({ checked, onChange, disabled = false, className, children, align = 'center' }: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  className?: string;
  children?: React.ReactNode;
  align?: 'center' | 'start';
}) {
  return (
    <label className={cn('checkbox-root', align === 'start' ? 'checkbox-align-start' : '', disabled ? 'is-disabled' : '', className)}>
      <input
        type="checkbox"
        className="checkbox-native"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span className="checkbox-box" aria-hidden="true">{checked && <Check size={12} strokeWidth={3.4} />}</span>
      {children !== undefined && children !== null && <span className="checkbox-text">{children}</span>}
    </label>
  );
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

const TOKEN_KEY = 'dnhub.session.token';
const WORKSPACE_KEY = 'dnhub.session.workspace';

export class ApiError extends Error {
  status: number;
  code: string;
  details?: unknown;
  requestId?: string;

  constructor(status: number, code: string, message: string, details?: unknown, requestId?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.requestId = requestId;
  }
}

type UnauthorizedHandler = () => void;
let unauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(fn: UnauthorizedHandler | null) {
  unauthorizedHandler = fn;
}

export function getToken(): string {
  try {
    return window.sessionStorage.getItem(TOKEN_KEY) || '';
  } catch {
    return '';
  }
}

export function setToken(token: string) {
  try {
    if (token) window.sessionStorage.setItem(TOKEN_KEY, token);
    else window.sessionStorage.removeItem(TOKEN_KEY);
  } catch {
    // 浏览器禁用存储时仍允许内存会话逻辑由 Context 维护
  }
}

export function getSavedWorkspaceId(): string {
  try {
    return window.sessionStorage.getItem(WORKSPACE_KEY) || '';
  } catch {
    return '';
  }
}

export function saveWorkspaceId(id: string) {
  try {
    if (id) window.sessionStorage.setItem(WORKSPACE_KEY, id);
    else window.sessionStorage.removeItem(WORKSPACE_KEY);
  } catch {
    // ignore
  }
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  rawResponse?: boolean;
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  const token = getToken();
  if (token) headers.Authorization = 'Bearer ' + token;
  const init: RequestInit = { method: options.method || 'GET', headers };
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(options.body);
  }
  const response = await fetch('/api/v1' + path, init);
  if (response.status === 401) {
    const data = await safeJSON(response);
    setToken('');
    if (unauthorizedHandler) unauthorizedHandler();
    throw new ApiError(401, data?.error?.code || 'UNAUTHORIZED', data?.error?.message || '登录状态已失效，请重新登录', data?.error?.details, data?.request_id);
  }
  if (options.rawResponse) {
    if (!response.ok) throw new ApiError(response.status, 'DOWNLOAD_FAILED', '下载文件失败');
    return (await response.blob()) as unknown as T;
  }
  const data = await safeJSON(response);
  if (!response.ok) {
    throw new ApiError(response.status, data?.error?.code || 'REQUEST_FAILED', data?.error?.message || ('请求失败（HTTP ' + response.status + '）'), data?.error?.details, data?.request_id);
  }
  return data as T;
}

async function safeJSON(response: Response): Promise<any> {
  try {
    return await response.json();
  } catch {
    return null;
  }
}

export async function downloadJobFile(jobId: string, fallbackName: string) {
  const token = getToken();
  const response = await fetch('/api/v1/exports/' + encodeURIComponent(jobId) + '/download', {
    headers: token ? { Authorization: 'Bearer ' + token } : {},
  });
  if (!response.ok) {
    const data = await safeJSON(response);
    throw new ApiError(response.status, data?.error?.code || 'DOWNLOAD_FAILED', data?.error?.message || '文件下载失败，可能已被清理');
  }
  const blob = await response.blob();
  const url = window.URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fallbackName || 'docnumhub-export.xlsx';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  window.setTimeout(function () { window.URL.revokeObjectURL(url); }, 1500);
}

function randomHex(bytesCount: number): string {
  const arr = new Uint8Array(bytesCount);
  if (window.crypto && window.crypto.getRandomValues) {
    window.crypto.getRandomValues(arr);
  } else {
    for (let i = 0; i < arr.length; i++) arr[i] = Math.floor(Math.random() * 256);
  }
  let out = '';
  for (let i = 0; i < arr.length; i++) out += ('0' + arr[i].toString(16)).slice(-2);
  return out;
}

export function makeUUID(): string {
  const hex = randomHex(16).split('');
  hex[12] = '4';
  hex[16] = '89ab'.charAt(Math.floor(Math.random() * 4));
  const s = hex.join('');
  return s.slice(0, 8) + '-' + s.slice(8, 12) + '-' + s.slice(12, 16) + '-' + s.slice(16, 20) + '-' + s.slice(20);
}

export function makeIdempotencyKey(): string {
  return 'web-' + Date.now().toString(36) + '-' + randomHex(12);
}

export async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 继续回退
    }
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.top = '-9999px';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function formatDateTime(value?: string | null): string {
  if (!value) return '—';
  const d = new Date(value);
  if (isNaN(d.getTime())) return value;
  const pad = (n: number) => (n < 10 ? '0' + n : String(n));
  return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
}

export function formatBytes(size: number): string {
  if (!size) return '0 B';
  if (size < 1024) return size + ' B';
  if (size < 1024 * 1024) return (size / 1024).toFixed(1) + ' KB';
  return (size / (1024 * 1024)).toFixed(2) + ' MB';
}

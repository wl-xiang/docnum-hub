import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Building2, Copy, RefreshCw, Sparkles, UserCheck, UserX, Users } from 'lucide-react';
import { apiRequest, ApiError, copyText } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import type { TestDataResult } from '../types';
import { AlertBox, Badge, Button, Card, PageHeader, useToast } from '../components/ui';

function roleLabel(role: string) {
  if (role === 'workspace_admin') return '工作区管理员';
  if (role === 'reviewer') return '审核员';
  return role;
}

function roleTone(role: string): 'blue' | 'green' | 'slate' {
  if (role === 'workspace_admin') return 'blue';
  if (role === 'reviewer') return 'green';
  return 'slate';
}

export default function AdminTestDataPage() {
  const { refreshMe } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<TestDataResult | null>(null);
  const [error, setError] = useState('');

  const generate = async () => {
    setLoading(true);
    setError('');
    try {
      const data = await apiRequest<TestDataResult>('/admin/test-data', { method: 'POST' });
      setResult(data);
      toast('success', '已生成 ' + data.workspace_count + ' 个测试工作区和 ' + data.user_count + ' 个测试账号');
      qc.invalidateQueries({ queryKey: ['workspaces-list'] });
      refreshMe();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '生成测试数据失败');
    } finally {
      setLoading(false);
    }
  };

  const copy = async (text: string, label: string) => {
    const ok = await copyText(text);
    if (ok) toast('success', label + '已复制到剪贴板');
    else toast('error', '复制失败，请手动选择复制');
  };

  return (
    <div className="stack-16">
      <PageHeader
        title="生成测试数据"
        subtitle="随机创建一批工作区和测试账号，便于直接体验申请、审核、号码池与导出等完整流程"
        actions={<Button variant="primary" loading={loading} onClick={generate}><Sparkles size={15} className="mr-1.5" />{result ? '再生成一批' : '生成测试数据'}</Button>}
      />

      <AlertBox kind="info">
        <div>每次点击会随机创建 2–4 个测试工作区和 6–10 个测试账号；所有测试账号密码统一为 <strong>{result?.password || 'test@1234'}</strong>，无需强制修改密码，可直接登录体验。</div>
        <div className="mt-1">部分测试账号会按不同角色（工作区管理员 / 审核员 / 普通成员）加入工作区，部分账号不会加入任何工作区。</div>
      </AlertBox>

      {error && <AlertBox kind="error">{error}</AlertBox>}

      {!result && (
        <Card>
          <div className="p-8 flex flex-col items-center justify-center text-center">
            <div className="h-12 w-12 rounded-xl bg-blue-50 text-blue-600 flex items-center justify-center mb-3">
              <Sparkles size={24} />
            </div>
            <div className="text-base font-semibold text-slate-900">还没有生成测试数据</div>
            <p className="text-sm text-slate-500 mt-1 mb-4 max-w-md">点击下方按钮即可随机创建测试工作区与测试账号，生成后会展示完整账号清单与工作区成员分布。</p>
            <Button variant="primary" loading={loading} onClick={generate}><Sparkles size={15} className="mr-1.5" />生成测试数据</Button>
          </div>
        </Card>
      )}

      {result && (
        <>
          <Card>
            <div className="p-5 flex flex-wrap items-center justify-between" style={{ rowGap: 12 }}>
              <div className="flex items-center">
                <div className="h-10 w-10 rounded-xl bg-blue-50 text-blue-600 flex items-center justify-center mr-3">
                  <Users size={20} />
                </div>
                <div>
                  <div className="text-xs text-slate-500">测试账号统一密码</div>
                  <div className="font-mono text-lg font-semibold text-slate-900">{result.password}</div>
                </div>
              </div>
              <div className="flex items-center inline-8">
                <Button size="sm" onClick={() => copy(result.password, '统一密码')}><Copy size={14} className="mr-1" />复制密码</Button>
                <Button size="sm" onClick={() => copy(result.users.map((u) => u.username + ' / ' + result.password).join('\n'), '全部测试账号')}><Copy size={14} className="mr-1" />复制全部账号</Button>
                <Button size="sm" variant="primary" loading={loading} onClick={generate}><RefreshCw size={14} className="mr-1" />再生成一批</Button>
              </div>
            </div>
          </Card>

          <div className="stat-grid">
            <Card><div className="p-4"><div className="text-xs text-slate-500">测试工作区</div><div className="mt-1 flex items-center text-2xl font-semibold text-slate-900"><Building2 size={18} className="mr-1.5 text-blue-600" />{result.workspace_count}<span className="ml-1.5 text-xs font-normal text-slate-500">个</span></div></div></Card>
            <Card><div className="p-4"><div className="text-xs text-slate-500">测试账号</div><div className="mt-1 flex items-center text-2xl font-semibold text-slate-900"><Users size={18} className="mr-1.5 text-blue-600" />{result.user_count}<span className="ml-1.5 text-xs font-normal text-slate-500">个</span></div></div></Card>
            <Card><div className="p-4"><div className="text-xs text-slate-500">已加入工作区</div><div className="mt-1 flex items-center text-2xl font-semibold text-emerald-700"><UserCheck size={18} className="mr-1.5" />{result.joined_user_count}<span className="ml-1.5 text-xs font-normal text-slate-500">个</span></div></div></Card>
            <Card><div className="p-4"><div className="text-xs text-slate-500">未加入工作区</div><div className="mt-1 flex items-center text-2xl font-semibold text-slate-700"><UserX size={18} className="mr-1.5" />{result.unjoined_user_count}<span className="ml-1.5 text-xs font-normal text-slate-500">个</span></div></div></Card>
          </div>

          <Card>
            <div className="px-5 pt-4 pb-3 border-b border-slate-100 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 m-0">测试账号清单</h3>
              <span className="text-xs text-slate-500">所有账号密码均为 {result.password}</span>
            </div>
            <div className="overflow-x-auto">
              <table className="data-table">
                <thead><tr><th>登录用户名</th><th>显示姓名</th><th>是否加入工作区</th><th>所属工作区与角色</th><th>操作</th></tr></thead>
                <tbody>
                  {result.users.map((u) => (
                    <tr key={u.id}>
                      <td className="font-mono text-xs font-medium text-slate-900">{u.username}</td>
                      <td>{u.display_name}</td>
                      <td>{u.joined ? <Badge tone="green">已加入</Badge> : <Badge tone="slate">未加入</Badge>}</td>
                      <td>
                        {u.workspaces.length === 0 ? (
                          <span className="text-xs text-slate-400">未加入任何工作区</span>
                        ) : (
                          <div className="stack-4">
                            {u.workspaces.map((m) => (
                              <div key={m.workspace_id} className="text-xs text-slate-700 flex flex-wrap items-center">
                                <span className="font-medium mr-1.5">{m.workspace_name}</span>
                                <span className="font-mono text-[10px] text-slate-400 mr-1.5">{m.workspace_code}</span>
                                {m.roles.length === 0 ? <Badge tone="slate">普通成员</Badge> : m.roles.map((r) => <span key={r} className="mr-1"><Badge tone={roleTone(r)}>{roleLabel(r)}</Badge></span>)}
                              </div>
                            ))}
                          </div>
                        )}
                      </td>
                      <td><Button size="sm" variant="ghost" onClick={() => copy(u.username, '用户名 ' + u.username)}><Copy size={13} className="mr-1" />复制用户名</Button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </Card>

          <Card>
            <div className="px-5 pt-4 pb-3 border-b border-slate-100 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 m-0">测试工作区及成员分布</h3>
              <span className="text-xs text-slate-500">共 {result.workspace_count} 个工作区</span>
            </div>
            <div className="p-4 stack-12">
              {result.workspaces.map((w) => (
                <div key={w.id} className="rounded-lg border border-slate-200 p-4 bg-white">
                  <div className="flex flex-wrap items-center justify-between" style={{ rowGap: 6 }}>
                    <div className="flex items-center">
                      <Building2 size={16} className="text-blue-600 mr-2" />
                      <span className="font-medium text-sm text-slate-900">{w.name}</span>
                      <span className="ml-2 font-mono text-[11px] text-slate-500 bg-slate-100 rounded px-1.5 py-0.5">{w.code}</span>
                    </div>
                    <span className="text-xs text-slate-500">成员 {w.members.length} 人</span>
                  </div>
                  <div className="mt-3 stack-4">
                    {w.members.map((m) => (
                      <div key={m.user_id} className="flex flex-wrap items-center text-xs text-slate-700">
                        <span className="font-medium mr-1.5">{m.display_name}</span>
                        <span className="font-mono text-[11px] text-slate-400 mr-2">@{m.username}</span>
                        {m.roles.length === 0 ? <Badge tone="slate">普通成员</Badge> : m.roles.map((r) => <span key={r} className="mr-1"><Badge tone={roleTone(r)}>{roleLabel(r)}</Badge></span>)}
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </Card>
        </>
      )}
    </div>
  );
}
import { FormEvent, useEffect, useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { FileStack, LockKeyhole, ShieldCheck, User } from 'lucide-react';
import { useAuth } from '../auth/AuthContext';
import { ApiError } from '../api/client';
import { AlertBox, Button, Field, Input } from '../components/ui';

export default function LoginPage() {
  const { user, login } = useAuth();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const navigate = useNavigate();
  const location = useLocation();
  const fromState = (location.state as { from?: string } | null)?.from;

  useEffect(() => {
    setError('');
  }, [username, password]);

  if (user && !user.must_change_password) {
    return <Navigate to="/dashboard" replace />;
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) {
      setError('请输入登录名和密码');
      return;
    }
    setSubmitting(true);
    try {
      const loggedUser = await login(username.trim(), password);
      if (loggedUser.must_change_password) navigate('/change-password', { replace: true });
      else navigate(fromState && fromState.startsWith('/') ? fromState : '/dashboard', { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '无法连接到服务器，请检查网络后重试');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="page-gradient-bg min-h-screen flex items-center justify-center px-4 py-12">
      <div className="w-full max-w-[430px]">
        <div className="text-center mb-7">
          <div className="mx-auto mb-4 h-14 w-14 rounded-2xl bg-blue-600 text-white flex items-center justify-center shadow-md">
            <FileStack size={28} />
          </div>
          <h1 className="text-2xl font-semibold text-slate-900 m-0">政府公文文号分发平台</h1>
          <p className="mt-2 text-sm text-slate-500 m-0">规范分配 · 审核留痕 · 终身不重号</p>
        </div>
        <div className="glass-surface p-8">
          <div className="mb-5">
            <h2 className="text-base font-semibold text-slate-800 m-0">账号登录</h2>
            <p className="text-xs text-slate-500 mt-1 mb-0">使用单位分配的登录账号进入系统</p>
          </div>
          <form onSubmit={onSubmit} className="stack-16">
            {error && <AlertBox kind="error">{error}</AlertBox>}
            <Field label="登录名" required>
              <div className="relative">
                <span className="absolute left-3 top-2.5 text-slate-400"><User size={16} /></span>
                <Input className="pl-9" value={username} onChange={(e) => setUsername(e.target.value)} placeholder="请输入登录名" autoComplete="username" />
              </div>
            </Field>
            <Field label="密码" required>
              <div className="relative">
                <span className="absolute left-3 top-2.5 text-slate-400"><LockKeyhole size={16} /></span>
                <Input type="password" className="pl-9" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="请输入密码" autoComplete="current-password" />
              </div>
            </Field>
            <Button type="submit" variant="primary" size="lg" className="w-full" loading={submitting}>
              登 录
            </Button>
          </form>
          <div className="mt-6 pt-4 border-t border-slate-200/80 flex items-center justify-center text-xs text-slate-500">
            <ShieldCheck size={14} className="mr-1.5 text-blue-600" />JWT 短时令牌 · bcrypt 加密 · 全程审计留痕
          </div>
        </div>
        <p className="text-center text-xs text-slate-500 mt-5 mb-0">首次登录或密码被重置后需先修改密码 · 支持 Chrome 82+</p>
      </div>
    </div>
  );
}

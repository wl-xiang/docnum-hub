import { FormEvent, useState } from 'react';
import { Navigate, useNavigate } from 'react-router-dom';
import { KeyRound } from 'lucide-react';
import { apiRequest, ApiError } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import { AlertBox, Button, Card, Field, Input, PasswordHintList, PageHeader } from '../components/ui';
import type { User } from '../types';

export default function ChangePasswordPage() {
  const { user, acceptSession, refreshMe, logout } = useAuth();
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  if (!user) return <Navigate to="/login" replace />;

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (newPassword !== confirmPassword) {
      setError('两次输入的新密码不一致');
      return;
    }
    setLoading(true);
    try {
      const data = await apiRequest<{ token: string; user: User }>('/auth/change-password', {
        method: 'POST',
        body: { old_password: oldPassword, new_password: newPassword },
      });
      acceptSession(data.token, data.user);
      await refreshMe();
      navigate('/dashboard', { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '修改密码失败，请稍后重试');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="page-gradient-bg min-h-screen py-10 px-4">
      <div className="max-w-[540px] mx-auto">
        <PageHeader title="修改登录密码" subtitle={user.must_change_password ? '首次登录或密码已被重置，修改密码后即可正常使用全部功能' : '定期更换密码可提升账号安全性'} />
        <Card className="p-7">
          <form onSubmit={onSubmit} className="stack-16">
            {error && <AlertBox kind="error">{error}</AlertBox>}
            <div className="flex items-center text-slate-700 font-medium">
              <KeyRound size={17} className="mr-2 text-blue-600" />密码安全验证
            </div>
            <Field label="原密码" required>
              <Input type="password" value={oldPassword} onChange={(e) => setOldPassword(e.target.value)} autoComplete="current-password" placeholder="输入当前密码或一次性初始密码" />
            </Field>
            <Field label="新密码" required>
              <Input type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} autoComplete="new-password" placeholder="输入新密码" />
              <div className="mt-2"><PasswordHintList value={newPassword} /></div>
            </Field>
            <Field label="确认新密码" required>
              <Input type="password" value={confirmPassword} onChange={(e) => setConfirmPassword(e.target.value)} autoComplete="new-password" placeholder="再次输入新密码" />
            </Field>
            <AlertBox kind="info">修改密码后所有旧登录令牌立即失效，本设备将自动换取新的登录状态。</AlertBox>
            <div className="flex justify-between items-center pt-1">
              <Button variant="ghost" onClick={() => logout()}>退出当前账号</Button>
              <Button type="submit" variant="primary" loading={loading}>确认修改并进入系统</Button>
            </div>
          </form>
        </Card>
      </div>
    </div>
  );
}

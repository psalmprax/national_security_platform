'use client';

import React, { Suspense, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { AlertCircle, Eye, EyeOff, Info } from 'lucide-react';
import { apiFetch } from '@/lib/api';
import { useAuth } from '@/lib/AuthContext';
import { AuthLayout } from '@/components/auth/AuthLayout';
import { Button } from '@/components/ui/button';
import { FormField, Input } from '@/components/ui/form';
import { Notice } from '@/components/ui/feedback';
import { phonePlaceholder, useDeployment } from '@/lib/deployment';

const REASONS: Record<string, string> = {
    session_expired: 'Your session ended after a period of inactivity. Sign in again to continue.',
    expired: 'Your session has expired. Sign in again to continue.',
    no_access: 'Your account has no dashboard access yet. Contact a security officer.',
};

function LoginForm() {
    const { login } = useAuth();
    const params = useSearchParams() ?? new URLSearchParams();
    const [phone, setPhone] = useState('');
    const deployment = useDeployment().data;
    const [password, setPassword] = useState('');
    const [show, setShow] = useState(false);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const reason = params.get('expired') ? REASONS.expired : REASONS[params.get('reason') || ''];

    const submit = async (e: React.FormEvent) => {
        e.preventDefault();
        setLoading(true);
        setError(null);
        try {
            const res = await apiFetch('/api/v1/auth/dashboard-login', {
                method: 'POST',
                body: JSON.stringify({ phone_number: phone.trim(), password }),
            });
            const data = await res.json().catch(() => ({}));
            if (res.ok && (data.token || data.success)) {
                await login(params.get('next'));
                return;
            }
            if (res.status === 401) setError('The phone number or password is incorrect.');
            else if (res.status === 403) setError('Your role does not have access to the command dashboard.');
            else if (res.status === 429) setError('Too many attempts. Wait a minute and try again.');
            else setError(data.message || 'Sign-in failed. Please try again.');
        } catch {
            setError('Cannot reach the platform. Check your network connection or contact the duty administrator.');
        } finally {
            setLoading(false);
        }
    };

    return (
        <>
            <h2 className="text-2xl font-semibold tracking-tight text-fg">Sign in</h2>
            <p className="mt-1 text-sm text-fg-muted">Use the phone number registered to your official account.</p>

            {reason && (
                <Notice tone="neutral" icon={<Info className="h-4 w-4" />} className="mt-6">
                    {reason}
                </Notice>
            )}

            <form onSubmit={submit} className="mt-6 space-y-4" noValidate>
                <FormField label="Phone number" htmlFor="phone">
                    <Input
                        id="phone"
                        type="tel"
                        inputMode="tel"
                        autoComplete="username"
                        placeholder={phonePlaceholder(deployment)}
                        value={phone}
                        onChange={(e) => setPhone(e.target.value)}
                        required
                        autoFocus
                        className="h-10 font-mono"
                    />
                </FormField>
                <FormField label="Password" htmlFor="password">
                    <div className="relative">
                        <Input
                            id="password"
                            type={show ? 'text' : 'password'}
                            autoComplete="current-password"
                            value={password}
                            onChange={(e) => setPassword(e.target.value)}
                            required
                            className="h-10 pr-10"
                        />
                        <button
                            type="button"
                            onClick={() => setShow((s) => !s)}
                            className="absolute right-1 top-1 flex h-8 w-8 items-center justify-center rounded text-fg-subtle hover:text-fg"
                            aria-label={show ? 'Hide password' : 'Show password'}
                        >
                            {show ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                        </button>
                    </div>
                </FormField>

                {error && (
                    <div role="alert" className="flex items-start gap-2 rounded border border-critical/30 bg-critical/8 px-3 py-2.5 text-sm text-critical">
                        <AlertCircle className="mt-0.5 h-4 w-4 flex-none" />
                        {error}
                    </div>
                )}

                <Button type="submit" variant="primary" size="lg" loading={loading} disabled={!phone || !password} className="w-full justify-center">
                    Sign in
                </Button>
            </form>

            <div className="mt-8 border-t border-line pt-6 text-sm text-fg-muted">
                New to the platform?{' '}
                <Link href="/request-access" className="font-medium text-accent hover:underline">
                    Request access
                </Link>
            </div>
            <p className="mt-6 text-xs leading-relaxed text-fg-subtle">
                This system is for authorised use only. Sessions close after 30 minutes of inactivity, and all access is recorded and
                may be audited.
            </p>
        </>
    );
}

export default function LoginPage() {
    return (
        <AuthLayout>
            <Suspense>
                <LoginForm />
            </Suspense>
        </AuthLayout>
    );
}

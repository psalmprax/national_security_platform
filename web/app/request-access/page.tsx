'use client';

import React, { useState } from 'react';
import Link from 'next/link';
import { AlertCircle, ArrowLeft, CheckCircle2 } from 'lucide-react';
import { apiFetch } from '@/lib/api';
import { cn } from '@/lib/cn';
import { AuthLayout } from '@/components/auth/AuthLayout';
import { Button } from '@/components/ui/button';
import { FormField, Input } from '@/components/ui/form';
import { phonePlaceholder, useDeployment } from '@/lib/deployment';

const ROLES = [
    { value: 'AGENCY_OFFICER', label: 'Agency officer', description: 'Police, security services, military or emergency services' },
    { value: 'CYBER_ANALYST', label: 'Intelligence analyst', description: 'Triage and verify incoming reports' },
    { value: 'TACTICAL_COMMAND', label: 'Tactical commander', description: 'Coordinate assets and missions' },
    { value: 'STRATEGIC_PLANNER', label: 'Strategic planner', description: 'National trends and reporting' },
    { value: 'TRADITIONAL_RULER', label: 'Traditional ruler', description: 'Community reporting via the mobile app' },
];

export default function RequestAccessPage() {
    const [form, setForm] = useState({ firstName: '', lastName: '', phone: '', email: '', password: '', role: 'AGENCY_OFFICER', rank: '', badge: '' });
    const deployment = useDeployment().data;
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [done, setDone] = useState(false);
    const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => setForm((f) => ({ ...f, [k]: e.target.value }));

    const passwordOk = form.password.length >= 10;
    const valid = form.firstName && form.lastName && form.phone && passwordOk;

    const submit = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!valid) return;
        setLoading(true);
        setError(null);
        try {
            const res = await apiFetch('/api/v1/auth/request-access', {
                method: 'POST',
                body: JSON.stringify({
                    phone_number: form.phone.trim(),
                    full_name: `${form.firstName} ${form.lastName}`.trim(),
                    email: form.email.trim(),
                    password: form.password,
                    role: form.role,
                    rank: form.rank || undefined,
                    badge_number: form.badge || undefined,
                }),
            });
            const data = await res.json().catch(() => ({}));
            if (res.ok) setDone(true);
            else setError(data.message || 'The request could not be submitted. Please try again.');
        } catch {
            setError('Cannot reach the platform. Check your network connection.');
        } finally {
            setLoading(false);
        }
    };

    if (done) {
        return (
            <AuthLayout>
                <div className="flex h-11 w-11 items-center justify-center rounded-md bg-success/12 text-success">
                    <CheckCircle2 className="h-6 w-6" />
                </div>
                <h2 className="mt-5 text-2xl font-semibold tracking-tight text-fg">Request submitted</h2>
                <p className="mt-2 text-sm text-fg-muted">
                    A security officer will verify your identity and role before activating the account. You will be contacted on{' '}
                    <span className="font-mono text-fg">{form.phone}</span>.
                </p>
                <Link href="/login" className="mt-8 inline-flex items-center gap-1.5 text-sm font-medium text-accent hover:underline">
                    <ArrowLeft className="h-4 w-4" /> Back to sign in
                </Link>
            </AuthLayout>
        );
    }

    const needsService = form.role === 'AGENCY_OFFICER' || form.role === 'TACTICAL_COMMAND';

    return (
        <AuthLayout>
            <Link href="/login" className="mb-6 inline-flex items-center gap-1.5 text-sm text-fg-muted hover:text-fg">
                <ArrowLeft className="h-4 w-4" /> Sign in
            </Link>
            <h2 className="text-2xl font-semibold tracking-tight text-fg">Request access</h2>
            <p className="mt-1 text-sm text-fg-muted">Accounts are approved by a security officer after identity verification.</p>

            <form onSubmit={submit} className="mt-6 space-y-4">
                <fieldset>
                    <legend className="mb-1.5 text-sm font-medium text-fg">Role</legend>
                    <div className="space-y-1.5">
                        {ROLES.filter((r) => r.value !== 'TRADITIONAL_RULER' || deployment?.traditional_rulers).map((r) => (
                            <label
                                key={r.value}
                                className={cn(
                                    'flex cursor-pointer items-start gap-3 rounded border px-3 py-2.5 transition-colors',
                                    form.role === r.value ? 'border-accent/60 bg-accent/8' : 'border-line hover:border-line-strong'
                                )}
                            >
                                <input
                                    type="radio"
                                    name="role"
                                    value={r.value}
                                    checked={form.role === r.value}
                                    onChange={() => setForm((f) => ({ ...f, role: r.value }))}
                                    className="mt-1 accent-[rgb(var(--accent))]"
                                />
                                <span>
                                    <span className="block text-sm font-medium text-fg">{r.label}</span>
                                    <span className="block text-xs text-fg-subtle">{r.description}</span>
                                </span>
                            </label>
                        ))}
                    </div>
                </fieldset>

                <div className="grid grid-cols-2 gap-3">
                    <FormField label="First name" htmlFor="fn" required>
                        <Input id="fn" autoComplete="given-name" value={form.firstName} onChange={set('firstName')} />
                    </FormField>
                    <FormField label="Last name" htmlFor="ln" required>
                        <Input id="ln" autoComplete="family-name" value={form.lastName} onChange={set('lastName')} />
                    </FormField>
                </div>
                <FormField label="Phone number" htmlFor="ph" required>
                    <Input id="ph" type="tel" autoComplete="tel" placeholder={phonePlaceholder(deployment)} className="font-mono" value={form.phone} onChange={set('phone')} />
                </FormField>
                <FormField label="Official email" htmlFor="em" hint="Use your agency address where you have one.">
                    <Input id="em" type="email" autoComplete="email" value={form.email} onChange={set('email')} />
                </FormField>
                {needsService && (
                    <div className="grid grid-cols-2 gap-3">
                        <FormField label="Rank" htmlFor="rk">
                            <Input id="rk" value={form.rank} onChange={set('rank')} />
                        </FormField>
                        <FormField label="Service number" htmlFor="bn">
                            <Input id="bn" className="font-mono" value={form.badge} onChange={set('badge')} />
                        </FormField>
                    </div>
                )}
                <FormField
                    label="Password"
                    htmlFor="pw"
                    required
                    error={form.password && !passwordOk ? 'Use at least 10 characters.' : undefined}
                    hint="At least 10 characters."
                >
                    <Input id="pw" type="password" autoComplete="new-password" value={form.password} onChange={set('password')} />
                </FormField>

                {error && (
                    <div role="alert" className="flex items-start gap-2 rounded border border-critical/30 bg-critical/8 px-3 py-2.5 text-sm text-critical">
                        <AlertCircle className="mt-0.5 h-4 w-4 flex-none" />
                        {error}
                    </div>
                )}

                <Button type="submit" variant="primary" size="lg" loading={loading} disabled={!valid} className="w-full justify-center">
                    Submit request
                </Button>
            </form>
        </AuthLayout>
    );
}

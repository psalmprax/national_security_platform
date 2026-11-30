'use client';

import React, { Suspense, useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Building2, Check, Fingerprint, IdCard, Plus, ShieldCheck, Users } from 'lucide-react';
import { Agency, apiFetch, updateUserClearance } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useAuth } from '@/lib/AuthContext';
import { can, roleLabel } from '@/lib/roles';
import { AdminUser, AuditRecord, qk, useAgencies, useAuditLog, usePermissions, useRoles, useUsers } from '@/lib/queries';
import {
    CLASSIFICATION_LEVELS,
    CLASSIFICATION_META,
    ClassificationKey,
    classificationKey,
    formatDate,
    formatDateTime,
    humanize,
    shortId,
    timeAgo,
} from '@/lib/format';
import { useTabParam } from '@/lib/useTabParam';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader } from '@/components/ui/panel';
import { Tabs, Segmented } from '@/components/ui/tabs';
import { Badge, ClassificationBadge, StatusBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { FormField, Input, SearchInput, Select } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Column, DataTable } from '@/components/ui/table';

const TABS = ['users', 'roles', 'agencies', 'audit'] as const;
type Tab = (typeof TABS)[number];

function AccessView() {
    const [tab, setTab] = useTabParam<Tab>(TABS, 'users');
    const users = useUsers();
    const pending = (users.data ?? []).filter((u) => String(u.status).toUpperCase() === 'PENDING').length;

    return (
        <Workspace
            fill
            header={
                <PageHeader
                    eyebrow="Administration"
                    title="Access control"
                    description="Who can see what. Every change here is written to the audit log."
                />
            }
            tabs={
                <Tabs<Tab>
                    value={tab}
                    onChange={setTab}
                    items={[
                        { id: 'users', label: 'Users & clearance', count: users.data?.length },
                        { id: 'roles', label: 'Roles & permissions' },
                        { id: 'agencies', label: 'Agencies' },
                        { id: 'audit', label: 'Audit log' },
                    ]}
                />
            }
        >
            {tab === 'users' && <UsersTab pending={pending} />}
            {tab === 'roles' && <RolesTab />}
            {tab === 'agencies' && <AgenciesTab />}
            {tab === 'audit' && <AuditTab />}
        </Workspace>
    );
}

// ---------------- Users ----------------

type UFilter = 'all' | 'pending' | 'active';

function UsersTab({ pending }: { pending: number }) {
    const users = useUsers();
    const { currentUserRole, user: me } = useAuth();
    const qc = useQueryClient();
    const [q, setQ] = useState('');
    const [role, setRole] = useState('all');
    const [filter, setFilter] = useState<UFilter>('all');
    const [change, setChange] = useState<{ user: AdminUser; level: ClassificationKey } | null>(null);
    const canManage = can(currentUserRole, 'manageUsers');

    const mutate = useMutation({
        mutationFn: async ({ id, level }: { id: string; level: string }) => {
            if (!(await updateUserClearance(id, level))) throw new Error('Clearance was not changed');
        },
        onSuccess: () => {
            toast.success('Clearance updated and logged');
            qc.invalidateQueries({ queryKey: qk.users });
            qc.invalidateQueries({ queryKey: qk.audit });
            setChange(null);
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const roles = useMemo(() => [...new Set((users.data ?? []).map((u) => u.role))].sort(), [users.data]);
    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (users.data ?? [])
            .filter((u) => role === 'all' || u.role === role)
            .filter((u) => filter === 'all' || (filter === 'pending' ? String(u.status).toUpperCase() === 'PENDING' : String(u.status).toUpperCase() === 'ACTIVE'))
            .filter((u) => !term || [u.full_name, u.phone_number, u.email].some((f) => String(f || '').toLowerCase().includes(term)))
            .sort((a, b) => (a.full_name || '').localeCompare(b.full_name || ''));
    }, [users.data, q, role, filter]);

    const columns: Column<AdminUser>[] = [
        {
            key: 'name',
            header: 'Name',
            cell: (u) => (
                <div>
                    <div className="font-medium text-fg">
                        {u.full_name || 'Unnamed'}
                        {u.id === me?.id && <span className="ml-2 text-xs font-normal text-fg-subtle">(you)</span>}
                    </div>
                    <div className="font-mono text-xs text-fg-subtle">{u.phone_number}</div>
                </div>
            ),
        },
        { key: 'role', header: 'Role', cell: (u) => <span className="text-fg-muted">{roleLabel(u.role)}</span> },
        {
            key: 'clearance',
            header: 'Clearance',
            width: '240px',
            cell: (u) => (
                <div className="flex items-center gap-2">
                    <ClassificationBadge level={u.clearance_level} />
                    {canManage && u.id !== me?.id && (
                        <Button
                            size="sm"
                            variant="ghost"
                            className="opacity-0 transition-opacity focus:opacity-100 group-hover:opacity-100"
                            onClick={() => setChange({ user: u, level: classificationKey(u.clearance_level) })}
                        >
                            Change
                        </Button>
                    )}
                </div>
            ),
        },
        { key: 'status', header: 'Status', cell: (u) => <StatusBadge status={u.status} /> },
        {
            key: 'id',
            header: 'Identity',
            cell: (u) => (
                <div className="flex items-center gap-3 text-xs">
                    <span className={cn('flex items-center gap-1', u.nin_verified ? 'text-success' : 'text-fg-subtle')} title="National Identification Number">
                        <IdCard className="h-3.5 w-3.5" /> NIN {u.nin_verified ? 'verified' : 'unverified'}
                    </span>
                    <span className={cn('flex items-center gap-1', u.biometric_enrolled ? 'text-success' : 'text-fg-subtle')}>
                        <Fingerprint className="h-3.5 w-3.5" /> {u.biometric_enrolled ? 'Biometric' : 'No biometric'}
                    </span>
                </div>
            ),
        },
        { key: 'since', header: 'Member since', align: 'right', cell: (u) => <span className="text-fg-muted">{formatDate(u.created_at)}</span> },
    ];

    return (
        <>
            <div className="flex flex-none flex-wrap items-center gap-2 border-b border-line px-6 py-2.5">
                <Segmented<UFilter>
                    value={filter}
                    onChange={setFilter}
                    items={[
                        { id: 'all', label: 'All' },
                        { id: 'active', label: 'Active' },
                        { id: 'pending', label: <span className={pending ? 'text-warning' : undefined}>Pending approval {pending}</span> },
                    ]}
                />
                <Select value={role} onChange={(e) => setRole(e.target.value)} className="w-[200px]" aria-label="Role">
                    <option value="all">All roles</option>
                    {roles.map((r) => (
                        <option key={r} value={r}>
                            {roleLabel(r)}
                        </option>
                    ))}
                </Select>
                <SearchInput value={q} onChange={setQ} placeholder="Search name, phone or email" className="ml-auto w-[280px]" />
            </div>
            {users.isError ? (
                <ErrorState description={users.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={rows}
                    getRowId={(u) => u.id}
                    loading={users.isLoading}
                    className="flex-1 px-3"
                    rowClassName={(u) => (String(u.status).toUpperCase() === 'PENDING' ? 'bg-warning/5' : undefined)}
                    empty={<EmptyState icon={<Users className="h-5 w-5" />} title="No users match" />}
                />
            )}

            <Dialog
                open={!!change}
                onClose={() => setChange(null)}
                size="sm"
                title="Change clearance"
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setChange(null)}>
                            Cancel
                        </Button>
                        <Button
                            variant="primary"
                            loading={mutate.isPending}
                            disabled={!change || change.level === classificationKey(change.user.clearance_level)}
                            onClick={() => change && mutate.mutate({ id: change.user.id, level: change.level })}
                        >
                            Confirm change
                        </Button>
                    </>
                }
            >
                {change && (
                    <div className="space-y-4 text-sm text-fg-muted">
                        <p>
                            Set the highest classification <span className="font-medium text-fg">{change.user.full_name}</span> ({roleLabel(change.user.role)}) may
                            see.
                        </p>
                        <FormField label="Clearance" htmlFor="clr">
                            <Select id="clr" value={change.level} onChange={(e) => setChange({ ...change, level: e.target.value as ClassificationKey })}>
                                {CLASSIFICATION_LEVELS.map((l) => (
                                    <option key={l} value={l}>
                                        {CLASSIFICATION_META[l].label}
                                    </option>
                                ))}
                            </Select>
                        </FormField>
                        <div className="flex items-center gap-2">
                            <ClassificationBadge level={change.user.clearance_level} />
                            <span>→</span>
                            <ClassificationBadge level={change.level} />
                        </div>
                        <p className="text-xs text-fg-subtle">Takes effect at their next sign-in; existing sessions keep the old clearance for up to 24 hours.</p>
                    </div>
                )}
            </Dialog>
        </>
    );
}

// ---------------- Roles ----------------

function RolesTab() {
    const roles = useRoles();
    const perms = usePermissions();
    const users = useUsers();

    const permNames = useMemo(() => {
        const all = new Set<string>((perms.data ?? []).map((p) => p.name));
        (roles.data ?? []).forEach((r) => r.permissions.forEach((p) => all.add(p)));
        return [...all].sort();
    }, [perms.data, roles.data]);

    const memberCount = (role: string) => (users.data ?? []).filter((u) => u.role.replace(/\s/g, '_').toUpperCase() === role.replace(/\s/g, '_').toUpperCase()).length;

    if (roles.isError) return <ErrorState description={roles.error.message} />;
    if (roles.isLoading) return <div className="m-6 skeleton h-64" />;
    if ((roles.data ?? []).length === 0) return <EmptyState title="No roles defined" />;

    return (
        <div className="min-h-0 flex-1 overflow-auto px-6 py-4">
            <div className="overflow-hidden rounded-md border border-line">
                <table className="w-full border-separate border-spacing-0 text-sm">
                    <thead className="sticky top-0 bg-surface">
                        <tr>
                            <th className="h-10 border-b border-line px-4 text-left text-xs font-medium text-fg-subtle">Permission</th>
                            {(roles.data ?? []).map((r) => (
                                <th key={r.id} className="h-10 border-b border-l border-line px-3 text-center text-xs font-medium text-fg-muted">
                                    <div className="text-fg">{roleLabel(r.name)}</div>
                                    <div className="font-normal text-fg-subtle">{memberCount(r.name)} users</div>
                                </th>
                            ))}
                        </tr>
                    </thead>
                    <tbody>
                        {permNames.map((p) => (
                            <tr key={p} className="hover:bg-raised/50">
                                <td className="h-10 border-b border-line px-4 font-mono text-xs text-fg-muted">{p}</td>
                                {(roles.data ?? []).map((r) => {
                                    const has = r.permissions.includes(p) || r.permissions.includes('all');
                                    return (
                                        <td key={r.id} className="h-10 border-b border-l border-line text-center">
                                            {has ? <Check className="mx-auto h-4 w-4 text-accent" aria-label="Granted" /> : <span className="text-fg-subtle">·</span>}
                                        </td>
                                    );
                                })}
                            </tr>
                        ))}
                    </tbody>
                </table>
            </div>
            <p className="mt-3 flex items-center gap-1.5 text-xs text-fg-subtle">
                <ShieldCheck className="h-3.5 w-3.5" /> Role definitions are managed in the core API. This view is read-only.
            </p>
        </div>
    );
}

// ---------------- Agencies ----------------

function AgenciesTab() {
    const agencies = useAgencies();
    const { currentUserRole } = useAuth();
    const qc = useQueryClient();
    const [open, setOpen] = useState(false);
    const [form, setForm] = useState({ name: '', acronym: '', type: 'POLICE', jurisdiction_scope: 'FEDERAL' });

    const create = useMutation({
        mutationFn: async () => {
            const res = await apiFetch('/api/v1/agencies', { method: 'POST', body: JSON.stringify(form) });
            if (!res.ok) throw new Error((await res.text().catch(() => '')) || 'Agency was not created');
        },
        onSuccess: () => {
            toast.success('Agency registered');
            qc.invalidateQueries({ queryKey: qk.agencies });
            setOpen(false);
            setForm({ name: '', acronym: '', type: 'POLICE', jurisdiction_scope: 'FEDERAL' });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const columns: Column<Agency>[] = [
        {
            key: 'name',
            header: 'Agency',
            cell: (a) => (
                <div className="flex items-center gap-3">
                    <span className="flex h-8 w-12 flex-none items-center justify-center rounded border border-line bg-raised font-mono text-xs font-semibold text-fg-muted">
                        {a.acronym || '—'}
                    </span>
                    <span className="font-medium text-fg">{a.name}</span>
                </div>
            ),
        },
        { key: 'type', header: 'Type', cell: (a) => <Badge>{humanize(a.type)}</Badge> },
        { key: 'scope', header: 'Jurisdiction', cell: (a) => <span className="text-fg-muted">{humanize(a.jurisdiction_scope)}</span> },
        {
            key: 'types',
            header: 'Responds to',
            cell: (a) => (
                <div className="flex flex-wrap gap-1">
                    {(a.alert_types ?? []).slice(0, 4).map((t) => (
                        <Badge key={t} tone="info">
                            {humanize(t)}
                        </Badge>
                    ))}
                    {(a.alert_types ?? []).length === 0 && <span className="text-fg-subtle">—</span>}
                </div>
            ),
        },
    ];

    return (
        <>
            <div className="flex flex-none items-center justify-between border-b border-line px-6 py-2.5">
                <span className="text-sm text-fg-muted">{agencies.data?.length ?? 0} agencies registered</span>
                {can(currentUserRole, 'manageUsers') && (
                    <Button variant="secondary" icon={<Plus className="h-4 w-4" />} onClick={() => setOpen(true)}>
                        Register agency
                    </Button>
                )}
            </div>
            {agencies.isError ? (
                <ErrorState description={agencies.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={agencies.data ?? []}
                    getRowId={(a) => a.id}
                    loading={agencies.isLoading}
                    className="flex-1 px-3"
                    empty={<EmptyState icon={<Building2 className="h-5 w-5" />} title="No agencies registered" />}
                />
            )}
            <Dialog
                open={open}
                onClose={() => setOpen(false)}
                title="Register agency"
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setOpen(false)}>
                            Cancel
                        </Button>
                        <Button variant="primary" loading={create.isPending} disabled={!form.name.trim()} onClick={() => create.mutate()}>
                            Register
                        </Button>
                    </>
                }
            >
                <div className="grid grid-cols-2 gap-4">
                    <FormField label="Full name" htmlFor="ag-name" required className="col-span-2">
                        <Input id="ag-name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
                    </FormField>
                    <FormField label="Acronym" htmlFor="ag-acr">
                        <Input id="ag-acr" className="font-mono uppercase" value={form.acronym} onChange={(e) => setForm({ ...form, acronym: e.target.value.toUpperCase() })} />
                    </FormField>
                    <FormField label="Type" htmlFor="ag-type">
                        <Select id="ag-type" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })}>
                            {['POLICE', 'MILITARY', 'PARAMILITARY', 'INTELLIGENCE', 'EMERGENCY', 'OTHER'].map((t) => (
                                <option key={t} value={t}>
                                    {humanize(t)}
                                </option>
                            ))}
                        </Select>
                    </FormField>
                    <FormField label="Jurisdiction" htmlFor="ag-scope" className="col-span-2">
                        <Select id="ag-scope" value={form.jurisdiction_scope} onChange={(e) => setForm({ ...form, jurisdiction_scope: e.target.value })}>
                            {['FEDERAL', 'STATE', 'LGA'].map((t) => (
                                <option key={t} value={t}>
                                    {humanize(t)}
                                </option>
                            ))}
                        </Select>
                    </FormField>
                </div>
            </Dialog>
        </>
    );
}

// ---------------- Audit ----------------

function renderChanges(changes: unknown) {
    if (!changes || typeof changes !== 'object') return <span className="text-fg-subtle">—</span>;
    const entries = Object.entries(changes as Record<string, unknown>).filter(([, v]) => v !== '' && v !== null && v !== undefined);
    if (entries.length === 0) return <span className="text-fg-subtle">—</span>;
    const c = changes as Record<string, unknown>;
    if ('from' in c && 'to' in c) {
        return (
            <span className="font-mono text-xs text-fg-muted">
                {String(c.from)} → <span className="text-fg">{String(c.to)}</span>
            </span>
        );
    }
    return (
        <span className="block max-w-[360px] truncate font-mono text-xs text-fg-muted" title={JSON.stringify(changes)}>
            {entries.map(([k, v]) => `${k}=${typeof v === 'string' && v.length > 18 ? `${v.slice(0, 12)}…` : String(v)}`).join('  ')}
        </span>
    );
}

function AuditTab() {
    const audit = useAuditLog();
    const users = useUsers();
    const [q, setQ] = useState('');
    const [action, setAction] = useState('all');
    const names = useMemo(() => new Map((users.data ?? []).map((u) => [u.id, u.full_name || u.phone_number])), [users.data]);
    const actions = useMemo(() => [...new Set((audit.data ?? []).map((a) => a.action))].sort(), [audit.data]);

    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (audit.data ?? [])
            .filter((a) => action === 'all' || a.action === action)
            .filter((a) => !term || [a.action, a.entity_id, a.actor_id, names.get(a.actor_id || '')].some((f) => String(f || '').toLowerCase().includes(term)))
            .sort((a, b) => +new Date(b.timestamp) - +new Date(a.timestamp));
    }, [audit.data, q, action, names]);

    const columns: Column<AuditRecord>[] = [
        {
            key: 'time',
            header: 'Time',
            width: '200px',
            cell: (a) => (
                <span title={formatDateTime(a.timestamp, { seconds: true })}>
                    {formatDateTime(a.timestamp)} <span className="text-fg-subtle">· {timeAgo(a.timestamp)}</span>
                </span>
            ),
        },
        { key: 'action', header: 'Action', cell: (a) => <span className="font-medium text-fg">{humanize(a.action)}</span> },
        { key: 'actor', header: 'By', cell: (a) => <span className="text-fg-muted">{names.get(a.actor_id || '') || <span className="font-mono">{shortId(a.actor_id)}</span>}</span> },
        { key: 'entity', header: 'Record', cell: (a) => <span className="font-mono text-xs text-fg-subtle">{shortId(a.entity_id)}</span> },
        { key: 'changes', header: 'Details', cell: (a) => renderChanges(a.changes) },
        { key: 'cls', header: 'Class.', width: '80px', cell: (a) => <ClassificationBadge level={a.classification_level} compact /> },
    ];

    return (
        <>
            <div className="flex flex-none flex-wrap items-center gap-2 border-b border-line px-6 py-2.5">
                <Select value={action} onChange={(e) => setAction(e.target.value)} className="w-[220px]" aria-label="Action">
                    <option value="all">All actions</option>
                    {actions.map((a) => (
                        <option key={a} value={a}>
                            {humanize(a)}
                        </option>
                    ))}
                </Select>
                <SearchInput value={q} onChange={setQ} placeholder="Search action, person or record" className="ml-auto w-[280px]" />
            </div>
            {audit.isError ? (
                <ErrorState description={audit.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={rows}
                    getRowId={(a) => a.id}
                    loading={audit.isLoading}
                    className="flex-1 px-3"
                    empty={<EmptyState title="No audit entries" />}
                />
            )}
        </>
    );
}

export default function AccessPage() {
    return (
        <Suspense>
            <AccessView />
        </Suspense>
    );
}

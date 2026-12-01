'use client';

import React, { Suspense, useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Building2, Check, Eye, Fingerprint, IdCard, Pencil, Plus, Trash2, Users } from 'lucide-react';
import { Agency, apiFetch } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useAuth } from '@/lib/AuthContext';
import { ADMINISTRATIVE_GROUP, can, grantable, normalizeRole, roleLabel } from '@/lib/roles';
import {
    AdminUser,
    AuditRecord,
    PermissionDef,
    RoleDef,
    qk,
    request,
    useAgencies,
    useAuditLog,
    usePermissionCatalogue,
    useRoles,
    useUsers,
} from '@/lib/queries';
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
import { Field, PageHeader } from '@/components/ui/panel';
import { Tabs, Segmented } from '@/components/ui/tabs';
import { Badge, ClassificationBadge, StatusBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState, Notice } from '@/components/ui/feedback';
import { FormField, Input, SearchInput, Select, Textarea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Column, DataTable } from '@/components/ui/table';
import { useAdminLabels } from '@/lib/deployment';
import { PartnersAdmin } from '@/components/registers/PartnersAdmin';

const TABS = ['users', 'roles', 'agencies', 'partners', 'audit'] as const;
type Tab = (typeof TABS)[number];

function AccessView() {
    const [tab, setTab] = useTabParam<Tab>(TABS, 'users');
    const { permissions } = useAuth();
    const users = useUsers();
    const roles = useRoles();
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
                        { id: 'roles', label: 'Roles & permissions', count: roles.data?.length },
                        { id: 'agencies', label: 'Agencies' },
                        ...(can(permissions, 'managePartners') ? [{ id: 'partners' as const, label: 'Partners' }] : []),
                        { id: 'audit', label: 'Audit log' },
                    ]}
                />
            }
        >
            {tab === 'users' && <UsersTab pending={pending} />}
            {tab === 'roles' && <RolesTab />}
            {tab === 'agencies' && <AgenciesTab />}
            {tab === 'partners' && <PartnersAdmin />}
            {tab === 'audit' && <AuditTab />}
        </Workspace>
    );
}

// ---------------- Shared ----------------

async function post(path: string, body: unknown, method = 'POST') {
    return request<{ success: boolean; message?: string }>(path, { method, body: JSON.stringify(body) });
}

/** Permissions that control access itself (only holders may pass them on). */
function useAdministrative() {
    const catalogue = usePermissionCatalogue();
    return useMemo(() => new Set((catalogue.data ?? []).filter((p) => p.group === ADMINISTRATIVE_GROUP).map((p) => p.name)), [catalogue.data]);
}

/**
 * Roles the signed-in user may hand out. Mirrors the API rule: operational
 * permissions are fine; administrative ones only if you hold them.
 */
function useAssignableRoles() {
    const roles = useRoles();
    const administrative = useAdministrative();
    const { permissions, user: me } = useAuth();
    return useMemo(() => {
        const isAdmin = normalizeRole(me?.role) === 'ADMIN';
        return (roles.data ?? []).filter((r) => isAdmin || (!r.immutable && grantable(r.permissions, permissions, administrative)));
    }, [roles.data, permissions, me?.role, administrative]);
}

/** Clearance levels the signed-in user may grant: up to their own. */
function useGrantableLevels() {
    const { user: me } = useAuth();
    const mine = CLASSIFICATION_LEVELS.indexOf(classificationKey(me?.clearance_level));
    return CLASSIFICATION_LEVELS.filter((_, i) => i <= mine);
}

// ---------------- Users ----------------

type UFilter = 'all' | 'pending' | 'active';
const isPending = (u: AdminUser) => String(u.status).toUpperCase() === 'PENDING';

function UsersTab({ pending }: { pending: number }) {
    const users = useUsers();
    const { permissions, user: me } = useAuth();
    const [q, setQ] = useState('');
    const [role, setRole] = useState('all');
    const [filter, setFilter] = useState<UFilter>('all');
    const [review, setReview] = useState<AdminUser | null>(null);
    const [manage, setManage] = useState<AdminUser | null>(null);
    const canManage = can(permissions, 'manageUsers');

    const roles = useMemo(() => [...new Set((users.data ?? []).map((u) => u.role))].sort(), [users.data]);
    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (users.data ?? [])
            .filter((u) => role === 'all' || u.role === role)
            .filter((u) => filter === 'all' || (filter === 'pending' ? isPending(u) : String(u.status).toUpperCase() === 'ACTIVE'))
            .filter((u) => !term || [u.full_name, u.phone_number, u.email].some((f) => String(f || '').toLowerCase().includes(term)))
            .sort((a, b) => Number(isPending(b)) - Number(isPending(a)) || (a.full_name || '').localeCompare(b.full_name || ''));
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
        {
            key: 'role',
            header: 'Role',
            cell: (u) => (
                <span className="text-fg-muted">
                    {isPending(u) && <span className="mr-1 text-xs text-fg-subtle">Requested:</span>}
                    {roleLabel(u.role)}
                </span>
            ),
        },
        { key: 'clearance', header: 'Clearance', cell: (u) => <ClassificationBadge level={u.clearance_level} /> },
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
        {
            key: 'since',
            header: 'Since',
            cell: (u) => <span className="text-fg-muted">{isPending(u) ? `Requested ${timeAgo(u.created_at)}` : formatDate(u.created_at)}</span>,
        },
        {
            key: 'actions',
            header: '',
            align: 'right',
            width: '120px',
            cell: (u) =>
                !canManage || u.id === me?.id ? null : isPending(u) ? (
                    <Button size="sm" variant="primary" onClick={() => setReview(u)}>
                        Review
                    </Button>
                ) : String(u.status).toUpperCase() === 'REJECTED' ? null : (
                    <Button size="sm" variant="ghost" className="opacity-0 transition-opacity focus:opacity-100 group-hover:opacity-100" onClick={() => setManage(u)}>
                        Manage
                    </Button>
                ),
        },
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
                        { id: 'pending', label: <span className={pending ? 'text-warning' : undefined}>Awaiting review {pending}</span> },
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
                    rowClassName={(u) => (isPending(u) ? 'bg-warning/5' : undefined)}
                    empty={<EmptyState icon={<Users className="h-5 w-5" />} title="No users match" />}
                />
            )}
            {review && <ReviewDialog user={review} onClose={() => setReview(null)} />}
            {manage && <ManageDialog user={manage} onClose={() => setManage(null)} />}
        </>
    );
}

function ReviewDialog({ user, onClose }: { user: AdminUser; onClose: () => void }) {
    const qc = useQueryClient();
    const assignable = useAssignableRoles();
    const levels = useGrantableLevels();
    const requested = normalizeRole(user.role);
    const [role, setRole] = useState<string>('');
    const [clearance, setClearance] = useState<ClassificationKey>('UNCLASSIFIED');
    const [note, setNote] = useState('');
    const [mode, setMode] = useState<'approve' | 'reject'>('approve');
    const chosen = role || (assignable.some((r) => r.name === requested) ? requested : '');
    const roleDef = assignable.find((r) => r.name === chosen);

    const done = (msg: string) => {
        toast.success(msg);
        qc.invalidateQueries({ queryKey: qk.users });
        qc.invalidateQueries({ queryKey: qk.audit });
        qc.invalidateQueries({ queryKey: qk.roles });
        onClose();
    };
    const approve = useMutation({
        mutationFn: () => post(`/api/v1/admin/users/${user.id}/approve`, { role: chosen, clearance_level: clearance, note }),
        onSuccess: () => done(`${user.full_name || 'User'} approved as ${roleLabel(chosen)}`),
        onError: (e: Error) => toast.error(e.message),
    });
    const reject = useMutation({
        mutationFn: () => post(`/api/v1/admin/users/${user.id}/reject`, { note }),
        onSuccess: () => done('Request rejected and logged'),
        onError: (e: Error) => toast.error(e.message),
    });

    return (
        <Dialog
            open
            onClose={onClose}
            title="Review access request"
            description="Your decision, role and clearance are written to the audit log."
            footer={
                mode === 'approve' ? (
                    <>
                        <Button variant="danger" className="mr-auto" onClick={() => setMode('reject')}>
                            Reject…
                        </Button>
                        <Button variant="ghost" onClick={onClose}>
                            Cancel
                        </Button>
                        <Button variant="primary" loading={approve.isPending} disabled={!chosen} icon={<Check className="h-4 w-4" />} onClick={() => approve.mutate()}>
                            Approve access
                        </Button>
                    </>
                ) : (
                    <>
                        <Button variant="ghost" onClick={() => setMode('approve')}>
                            Back
                        </Button>
                        <Button variant="danger" loading={reject.isPending} disabled={!note.trim()} onClick={() => reject.mutate()}>
                            Confirm rejection
                        </Button>
                    </>
                )
            }
        >
            <div className="space-y-5 text-sm">
                <dl className="grid grid-cols-2 gap-x-4 gap-y-3 rounded border border-line bg-raised/40 p-3">
                    <Field label="Applicant">{user.full_name || 'Unnamed'}</Field>
                    <Field label="Phone" mono>
                        {user.phone_number}
                    </Field>
                    <Field label="Requested role">{roleLabel(user.role)}</Field>
                    <Field label="Submitted">{formatDateTime(user.created_at)}</Field>
                    <Field label="Agency">
                        {user.agency_name ? (
                            <span title="Approving confirms this membership; until then it gives no access to the agency’s fleet or missions.">
                                {user.agency_name} <span className="text-fg-subtle">· declared</span>
                            </span>
                        ) : (
                            '—'
                        )}
                    </Field>
                    <Field label="Email">{user.email || '—'}</Field>
                    <Field label="Identity">
                        <span className={user.nin_verified ? 'text-success' : 'text-warning'}>NIN {user.nin_verified ? 'verified' : 'not verified'}</span>
                    </Field>
                </dl>

                {mode === 'approve' ? (
                    <>
                        <div className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)] gap-4">
                            <FormField
                                label="Grant role"
                                htmlFor="rv-role"
                                hint={chosen && chosen !== requested ? 'Differs from the role requested' : undefined}
                                error={!assignable.length ? 'You cannot assign any role' : undefined}
                            >
                                <Select id="rv-role" value={chosen} onChange={(e) => setRole(e.target.value)}>
                                    {!chosen && <option value="">Choose a role…</option>}
                                    {assignable.map((r) => (
                                        <option key={r.name} value={r.name}>
                                            {roleLabel(r.name)}
                                            {r.name === requested ? ' (requested)' : ''}
                                        </option>
                                    ))}
                                </Select>
                            </FormField>
                            <FormField label="Clearance" htmlFor="rv-clr" hint="Up to your own clearance">
                                <Select id="rv-clr" value={clearance} onChange={(e) => setClearance(e.target.value as ClassificationKey)}>
                                    {levels.map((l) => (
                                        <option key={l} value={l}>
                                            {CLASSIFICATION_META[l].label}
                                        </option>
                                    ))}
                                </Select>
                            </FormField>
                        </div>
                        {roleDef && (
                            <div>
                                <div className="eyebrow mb-2">This role can</div>
                                <PermissionChips perms={roleDef.permissions} />
                            </div>
                        )}
                        {!assignable.some((r) => r.name === requested) && (
                            <Notice tone="warning" title="You cannot grant the requested role">
                                {roleLabel(user.role)} includes administrative permissions you do not hold. Grant a different role, or ask someone with broader access to
                                review this request.
                            </Notice>
                        )}
                        <FormField label="Note" htmlFor="rv-note" hint="Optional. Kept with the decision.">
                            <Textarea id="rv-note" value={note} onChange={(e) => setNote(e.target.value)} className="min-h-[64px]" />
                        </FormField>
                    </>
                ) : (
                    <FormField label="Reason for rejection" htmlFor="rv-reason" required hint="Kept with the decision in the audit log.">
                        <Textarea id="rv-reason" autoFocus value={note} onChange={(e) => setNote(e.target.value)} />
                    </FormField>
                )}
            </div>
        </Dialog>
    );
}

function ManageDialog({ user, onClose }: { user: AdminUser; onClose: () => void }) {
    const qc = useQueryClient();
    const assignable = useAssignableRoles();
    const levels = useGrantableLevels();
    const current = normalizeRole(user.role);
    const [role, setRole] = useState(current);
    const [level, setLevel] = useState<ClassificationKey>(classificationKey(user.clearance_level));
    const canTouch = assignable.some((r) => r.name === current) && levels.includes(classificationKey(user.clearance_level));
    const changed = role !== current || level !== classificationKey(user.clearance_level);

    const save = useMutation({
        mutationFn: async () => {
            if (role !== current) await post(`/api/v1/admin/users/${user.id}/role`, { role });
            if (level !== classificationKey(user.clearance_level)) await post(`/api/v1/admin/users/${user.id}/clearance`, { level });
        },
        onSuccess: () => {
            toast.success('Access updated and logged');
            qc.invalidateQueries({ queryKey: qk.users });
            qc.invalidateQueries({ queryKey: qk.audit });
            qc.invalidateQueries({ queryKey: qk.roles });
            onClose();
        },
        onError: (e: Error) => {
            toast.error(e.message);
            qc.invalidateQueries({ queryKey: qk.users });
        },
    });

    return (
        <Dialog
            open
            onClose={onClose}
            size="sm"
            title={`Manage ${user.full_name || 'user'}`}
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>
                        Cancel
                    </Button>
                    <Button variant="primary" loading={save.isPending} disabled={!changed || !canTouch} onClick={() => save.mutate()}>
                        Save changes
                    </Button>
                </>
            }
        >
            {!canTouch ? (
                <Notice tone="warning" title="Outside your authority">
                    This user holds administrative permissions or a clearance above yours, so only someone with broader access can change their access.
                </Notice>
            ) : (
                <div className="space-y-4 text-sm">
                    <FormField label="Role" htmlFor="mg-role">
                        <Select id="mg-role" value={role} onChange={(e) => setRole(e.target.value)}>
                            {assignable.map((r) => (
                                <option key={r.name} value={r.name}>
                                    {roleLabel(r.name)}
                                </option>
                            ))}
                        </Select>
                    </FormField>
                    <FormField label="Clearance" htmlFor="mg-clr" hint="The highest classification they may read.">
                        <Select id="mg-clr" value={level} onChange={(e) => setLevel(e.target.value as ClassificationKey)}>
                            {levels.map((l) => (
                                <option key={l} value={l}>
                                    {CLASSIFICATION_META[l].label}
                                </option>
                            ))}
                        </Select>
                    </FormField>
                    {level !== classificationKey(user.clearance_level) && (
                        <div className="flex items-center gap-2">
                            <ClassificationBadge level={user.clearance_level} />
                            <span className="text-fg-subtle">→</span>
                            <ClassificationBadge level={level} />
                        </div>
                    )}
                    <p className="text-xs text-fg-subtle">Applies to their open sessions within 30 seconds.</p>
                </div>
            )}
        </Dialog>
    );
}

// ---------------- Roles ----------------

function PermissionChips({ perms }: { perms: string[] }) {
    const catalogue = usePermissionCatalogue();
    const desc = new Map((catalogue.data ?? []).map((p) => [p.name, p.description]));
    if (perms.length === 0) return <span className="text-xs text-fg-subtle">No dashboard permissions</span>;
    return (
        <div className="flex flex-wrap gap-1">
            {perms.map((p) => (
                <span key={p} title={desc.get(p)} className="rounded border border-line bg-raised px-1.5 py-0.5 font-mono text-xs text-fg-muted">
                    {p}
                </span>
            ))}
        </div>
    );
}

type RView = 'list' | 'matrix';

function RolesTab() {
    const roles = useRoles();
    const catalogue = usePermissionCatalogue();
    const { permissions, user: me } = useAuth();
    const [view, setView] = useState<RView>('list');
    const [editing, setEditing] = useState<RoleDef | 'new' | null>(null);
    const canEdit = can(permissions, 'manageRoles');
    const isAdmin = normalizeRole(me?.role) === 'ADMIN';
    const mine = useMemo(() => new Set(permissions), [permissions]);
    const administrative = useAdministrative();
    const myRole = normalizeRole(me?.role);
    const withinMine = (r: RoleDef) => isAdmin || (r.name !== myRole && grantable(r.permissions, permissions, administrative));

    const groups = useMemo(() => {
        const m = new Map<string, PermissionDef[]>();
        (catalogue.data ?? []).forEach((p) => m.set(p.group, [...(m.get(p.group) ?? []), p]));
        return [...m.entries()];
    }, [catalogue.data]);

    if (roles.isError) return <ErrorState description={roles.error.message} />;

    const columns: Column<RoleDef>[] = [
        {
            key: 'name',
            header: 'Role',
            cell: (r) => (
                <div>
                    <div className="flex items-center gap-2 font-medium text-fg">
                        {roleLabel(r.name)}
                        {r.immutable ? <Badge tone="neutral">Fixed</Badge> : r.is_system ? <Badge tone="neutral">Built-in</Badge> : <Badge tone="info">Custom</Badge>}
                    </div>
                    <div className="font-mono text-xs text-fg-subtle">{r.name}</div>
                </div>
            ),
        },
        { key: 'desc', header: 'Description', cell: (r) => <span className="line-clamp-2 text-fg-muted">{r.description || '—'}</span> },
        {
            key: 'perms',
            header: 'Permissions',
            cell: (r) => (
                <span className="font-mono text-fg-muted">
                    {r.immutable ? 'All' : r.permissions.length}
                    <span className="ml-1 font-sans text-xs text-fg-subtle">
                        {r.immutable ? '' : `· ${r.permissions.filter((p) => p.startsWith('view.')).length} workspace${r.permissions.filter((p) => p.startsWith('view.')).length === 1 ? '' : 's'}`}
                    </span>
                </span>
            ),
        },
        { key: 'users', header: 'Users', align: 'right', cell: (r) => <span className="font-mono text-fg-muted">{r.user_count}</span> },
        {
            key: 'edit',
            header: '',
            align: 'right',
            width: '100px',
            cell: (r) => (
                <Button size="sm" variant="ghost" icon={r.immutable || !canEdit || !withinMine(r) ? <Eye className="h-3.5 w-3.5" /> : <Pencil className="h-3.5 w-3.5" />} onClick={() => setEditing(r)}>
                    {r.immutable || !canEdit || !withinMine(r) ? 'View' : 'Edit'}
                </Button>
            ),
        },
    ];

    return (
        <>
            <div className="flex flex-none items-center gap-2 border-b border-line px-6 py-2.5">
                <Segmented<RView>
                    value={view}
                    onChange={setView}
                    items={[
                        { id: 'list', label: 'Roles' },
                        { id: 'matrix', label: 'Compare permissions' },
                    ]}
                />
                <span className="ml-2 text-xs text-fg-subtle">Changes take effect on every server within 30 seconds.</span>
                {canEdit && (
                    <Button variant="secondary" className="ml-auto" icon={<Plus className="h-4 w-4" />} onClick={() => setEditing('new')}>
                        New role
                    </Button>
                )}
            </div>

            {view === 'list' ? (
                <DataTable
                    columns={columns}
                    rows={roles.data ?? []}
                    getRowId={(r) => r.name}
                    loading={roles.isLoading}
                    onRowClick={(r) => setEditing(r)}
                    className="flex-1 px-3"
                    empty={<EmptyState title="No roles defined" />}
                />
            ) : (
                <div className="min-h-0 flex-1 overflow-auto px-6 py-4">
                    <div className="overflow-x-auto rounded-md border border-line">
                        <table className="w-full border-separate border-spacing-0 text-sm">
                            <thead className="sticky top-0 z-10 bg-surface">
                                <tr>
                                    <th className="sticky left-0 h-12 min-w-[260px] border-b border-line bg-surface px-4 text-left text-xs font-medium text-fg-subtle">Permission</th>
                                    {(roles.data ?? []).map((r) => (
                                        <th key={r.name} className="h-12 min-w-[96px] border-b border-l border-line px-2 text-center text-xs font-medium text-fg-muted">
                                            <div className="text-fg">{roleLabel(r.name)}</div>
                                            <div className="font-normal text-fg-subtle">
                                                {r.user_count} {r.user_count === 1 ? 'user' : 'users'}
                                            </div>
                                        </th>
                                    ))}
                                </tr>
                            </thead>
                            <tbody>
                                {groups.map(([group, perms]) => (
                                    <React.Fragment key={group}>
                                        <tr>
                                            <td colSpan={(roles.data?.length ?? 0) + 1} className="border-b border-line bg-raised/60 px-4 py-1.5 text-xs font-semibold text-fg-muted">
                                                {group}
                                            </td>
                                        </tr>
                                        {perms.map((p) => (
                                            <tr key={p.name} className="hover:bg-raised/50">
                                                <td className="sticky left-0 border-b border-line bg-surface px-4 py-2">
                                                    <div className="text-fg">{p.description}</div>
                                                    <div className="font-mono text-xs text-fg-subtle">{p.name}</div>
                                                </td>
                                                {(roles.data ?? []).map((r) => (
                                                    <td key={r.name} className="border-b border-l border-line text-center">
                                                        {r.immutable || r.permissions.includes(p.name) ? (
                                                            <Check className="mx-auto h-4 w-4 text-accent" aria-label="Granted" />
                                                        ) : (
                                                            <span className="text-fg-subtle">·</span>
                                                        )}
                                                    </td>
                                                ))}
                                            </tr>
                                        ))}
                                    </React.Fragment>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </div>
            )}

            {editing && (
                <RoleEditor
                    role={editing === 'new' ? undefined : editing}
                    groups={groups}
                    readOnly={editing !== 'new' && (editing.immutable || !canEdit || !withinMine(editing))}
                    ownRole={editing !== 'new' && !isAdmin && editing.name === myRole}
                    canGrant={(p) => isAdmin || mine.has(p) || !administrative.has(p)}
                    onClose={() => setEditing(null)}
                />
            )}
        </>
    );
}

const ROLE_NAME = /^[A-Z][A-Z0-9_]{2,39}$/;

function RoleEditor({
    role,
    groups,
    readOnly,
    ownRole,
    canGrant,
    onClose,
}: {
    role?: RoleDef;
    groups: [string, PermissionDef[]][];
    readOnly: boolean;
    ownRole?: boolean;
    canGrant: (perm: string) => boolean;
    onClose: () => void;
}) {
    const qc = useQueryClient();
    const creating = !role;
    const [name, setName] = useState(role?.name ?? '');
    const [description, setDescription] = useState(role?.description ?? '');
    const [perms, setPerms] = useState<Set<string>>(new Set(role?.permissions ?? []));
    const [confirmDelete, setConfirmDelete] = useState(false);
    const nameOk = !creating || ROLE_NAME.test(name);
    const dirty =
        creating || description !== (role?.description ?? '') || perms.size !== role.permissions.length || role.permissions.some((p) => !perms.has(p));

    const finish = (msg: string) => {
        toast.success(msg);
        qc.invalidateQueries({ queryKey: qk.roles });
        qc.invalidateQueries({ queryKey: qk.audit });
        onClose();
    };
    const save = useMutation({
        mutationFn: () =>
            creating
                ? post('/api/v1/admin/roles', { name, description, permissions: [...perms] })
                : post(`/api/v1/admin/roles/${encodeURIComponent(role.name)}`, { description, permissions: [...perms] }, 'PUT'),
        onSuccess: () => finish(creating ? `Role ${name} created` : 'Role saved; applies within 30 seconds'),
        onError: (e: Error) => toast.error(e.message),
    });
    const remove = useMutation({
        mutationFn: () => post(`/api/v1/admin/roles/${encodeURIComponent(role!.name)}`, {}, 'DELETE'),
        onSuccess: () => finish('Role deleted'),
        onError: (e: Error) => toast.error(e.message),
    });

    const toggle = (p: string) =>
        setPerms((prev) => {
            const next = new Set(prev);
            if (next.has(p)) next.delete(p);
            else next.add(p);
            return next;
        });

    const deletable = !!role && !role.is_system && !role.immutable && !readOnly;

    return (
        <Dialog
            open
            onClose={onClose}
            size="lg"
            title={creating ? 'New role' : readOnly ? roleLabel(role.name) : `Edit ${roleLabel(role.name)}`}
            description={
                role?.immutable
                    ? 'The administrator role always holds every permission and cannot be changed.'
                    : ownRole
                      ? 'This is your own role. Someone else with role management must change it, so nobody can widen their own access.'
                      : readOnly
                        ? 'You can view this role but not change it.'
                      : 'Administrative permissions can only be granted by someone who holds them. Every change is written to the audit log.'
            }
            footer={
                readOnly ? (
                    <Button variant="secondary" onClick={onClose}>
                        Close
                    </Button>
                ) : (
                    <>
                        {deletable &&
                            (confirmDelete ? (
                                <Button variant="danger" className="mr-auto" loading={remove.isPending} onClick={() => remove.mutate()}>
                                    Confirm delete
                                </Button>
                            ) : (
                                <Button
                                    variant="ghost"
                                    className="mr-auto text-critical"
                                    icon={<Trash2 className="h-4 w-4" />}
                                    disabled={role.user_count > 0}
                                    title={role.user_count > 0 ? 'Reassign its users first' : undefined}
                                    onClick={() => setConfirmDelete(true)}
                                >
                                    Delete role
                                </Button>
                            ))}
                        <Button variant="ghost" onClick={onClose}>
                            Cancel
                        </Button>
                        <Button variant="primary" loading={save.isPending} disabled={!dirty || !nameOk || (creating && !name)} onClick={() => save.mutate()}>
                            {creating ? 'Create role' : 'Save role'}
                        </Button>
                    </>
                )
            }
        >
            <div className="space-y-5 text-sm">
                <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)] gap-4">
                    <FormField
                        label="Name"
                        htmlFor="rl-name"
                        required={creating}
                        error={creating && name && !nameOk ? 'Capital letters, digits and underscores; 3–40 characters' : undefined}
                        hint={creating ? 'For example FIELD_MEDIC' : role?.user_count ? `${role.user_count} ${role.user_count === 1 ? 'user holds' : 'users hold'} this role` : undefined}
                    >
                        <Input
                            id="rl-name"
                            className="font-mono uppercase"
                            value={name}
                            disabled={!creating}
                            onChange={(e) => setName(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, '_'))}
                        />
                    </FormField>
                    <FormField label="Description" htmlFor="rl-desc">
                        <Input id="rl-desc" value={description} disabled={readOnly} onChange={(e) => setDescription(e.target.value)} placeholder="What this role is for" />
                    </FormField>
                </div>

                {role?.immutable ? null : (
                    <div className="max-h-[48vh] space-y-4 overflow-y-auto pr-1">
                        {groups.map(([group, list]) => (
                            <fieldset key={group}>
                                <legend className="eyebrow mb-2">{group}</legend>
                                <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
                                    {list.map((p) => {
                                        const allowed = canGrant(p.name);
                                        const disabled = readOnly || (!allowed && !perms.has(p.name));
                                        return (
                                            <label
                                                key={p.name}
                                                className={cn(
                                                    'flex items-start gap-2.5 rounded border px-2.5 py-2 transition-colors',
                                                    perms.has(p.name) ? 'border-accent/40 bg-accent/5' : 'border-line',
                                                    disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer hover:bg-raised'
                                                )}
                                                title={!allowed ? 'Administrative permission you do not hold, so you cannot grant it' : undefined}
                                            >
                                                <input
                                                    type="checkbox"
                                                    className="mt-0.5 h-4 w-4 flex-none accent-accent"
                                                    checked={perms.has(p.name)}
                                                    disabled={disabled}
                                                    onChange={() => toggle(p.name)}
                                                />
                                                <span className="min-w-0">
                                                    <span className="block text-fg">{p.description}</span>
                                                    <span className="font-mono text-xs text-fg-subtle">{p.name}</span>
                                                </span>
                                            </label>
                                        );
                                    })}
                                </div>
                            </fieldset>
                        ))}
                    </div>
                )}
                {!readOnly && ![...perms].some((p) => p.startsWith('view.')) && (
                    <Notice tone="neutral">Without a workspace permission, users with this role can sign in to the API but will not see a dashboard.</Notice>
                )}
            </div>
        </Dialog>
    );
}

// ---------------- Agencies ----------------

function AgenciesTab() {
    const agencies = useAgencies();
    const { permissions } = useAuth();
    const qc = useQueryClient();
    const [open, setOpen] = useState(false);
    const [form, setForm] = useState({ name: '', acronym: '', type: 'POLICE', jurisdiction_scope: 'FEDERAL' });
    const labels = useAdminLabels();
    // Stored values stay FEDERAL / STATE / LGA; each country sees its own names.
    const scopeLabel: Record<string, string> = { FEDERAL: 'National', STATE: labels.level1, LGA: labels.level2 };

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
        { key: 'scope', header: 'Jurisdiction', cell: (a) => <span className="text-fg-muted">{scopeLabel[String(a.jurisdiction_scope).toUpperCase()] ?? humanize(a.jurisdiction_scope)}</span> },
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
                {can(permissions, 'manageAgencies') && (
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
                                    {scopeLabel[t]}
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

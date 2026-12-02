'use client';

import React, { useMemo, useState } from 'react';
import Link from 'next/link';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { BatteryLow, Copy, KeyRound, Pencil, Plus, RadioTower, ShieldAlert, TriangleAlert, Waypoints } from 'lucide-react';
import { useAuth } from '@/lib/AuthContext';
import { can, canAccess } from '@/lib/roles';
import { qk, request, useAssets, useSensorEvents, useSensors } from '@/lib/queries';
import { GeofencesDrawer } from '@/components/ops/GeofencesDrawer';
import {
    HEALTH_LABEL,
    HEALTH_TONE,
    healthCounts,
    needsAttention,
    rejectedTotal,
    Sensor,
    SensorCredentials,
    SensorProof,
    SENSOR_ID_PATTERN,
    sensorHealth,
    THRESHOLD_CLASSES,
    TRACKER_CLASSES,
} from '@/lib/sensors';
import { formatDateTime, formatNumber, humanize, timeAgo } from '@/lib/format';
import { Workspace } from '@/components/shell/Workspace';
import { Field, PageHeader } from '@/components/ui/panel';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Stat } from '@/components/ui/stat';
import { Segmented } from '@/components/ui/tabs';
import { EmptyState, ErrorState, LiveDot, Notice } from '@/components/ui/feedback';
import { FormField, Input, SearchInput, Select } from '@/components/ui/form';
import { Dialog, Drawer } from '@/components/ui/overlay';
import { Column, DataTable } from '@/components/ui/table';

type Filter = 'all' | 'attention' | 'disabled';

function num(v: string): number | null {
    if (v.trim() === '') return null;
    const n = Number(v);
    return Number.isFinite(n) ? n : NaN;
}

export default function SensorsPage() {
    const { permissions } = useAuth();
    const registry = useSensors();
    const [filter, setFilter] = useState<Filter>('all');
    const [query, setQuery] = useState('');
    const [selected, setSelected] = useState<string | null>(null);
    const [registering, setRegistering] = useState(false);
    const [credentials, setCredentials] = useState<SensorCredentials | null>(null);
    const [zones, setZones] = useState(false);
    const canManage = can(permissions, 'manageSensors');

    const sensors = useMemo(() => registry.data?.sensors ?? [], [registry.data]);
    // Judge health as of the last refresh, so rows do not change between polls.
    const now = registry.dataUpdatedAt || 0;
    const counts = useMemo(() => healthCounts(sensors, now), [sensors, now]);

    const rows = useMemo(() => {
        const q = query.trim().toLowerCase();
        return sensors.filter((s) => {
            if (filter === 'attention' && !needsAttention(s, now)) return false;
            if (filter === 'disabled' && s.status === 'ACTIVE') return false;
            return !q || [s.id, s.name, s.device_class, s.tenant].some((v) => v.toLowerCase().includes(q));
        });
    }, [sensors, filter, query, now]);

    const summary = registry.data?.summary;
    const columns: Column<Sensor>[] = [
        {
            key: 'name',
            header: 'Sensor',
            cell: (s) => (
                <div className="min-w-0">
                    <div className="truncate font-medium text-fg">{s.name}</div>
                    <div className="font-mono text-xs text-fg-subtle">{s.id}</div>
                </div>
            ),
        },
        { key: 'class', header: 'Type', cell: (s) => <Badge>{humanize(s.device_class)}</Badge> },
        {
            key: 'health',
            header: 'Connection',
            cell: (s) => {
                const h = sensorHealth(s, now);
                return (
                    <span className="flex items-center gap-2">
                        <LiveDot tone={HEALTH_TONE[h]} pulse={h === 'online'} />
                        <span className="text-fg">{HEALTH_LABEL[h]}</span>
                        <span className="text-xs text-fg-subtle">{s.last_seen_at ? timeAgo(s.last_seen_at) : ''}</span>
                    </span>
                );
            },
        },
        {
            key: 'battery',
            header: 'Battery',
            align: 'right',
            cell: (s) =>
                s.battery_pct == null ? (
                    <span className="text-fg-subtle">—</span>
                ) : (
                    <span className={s.battery_pct < 20 ? 'font-medium text-critical' : 'text-fg-muted'}>
                        {s.battery_pct < 20 && <BatteryLow className="mr-1 inline h-3.5 w-3.5" aria-hidden />}
                        {s.battery_pct}%
                    </span>
                ),
        },
        {
            key: 'status',
            header: 'Status',
            cell: (s) => <Badge tone={s.status === 'ACTIVE' ? 'success' : 'neutral'}>{humanize(s.status)}</Badge>,
        },
    ];

    return (
        <Workspace
            fill
            header={
                <PageHeader
                    eyebrow="Operations"
                    title="Sensors"
                    description="Panic buttons, gunshot detectors, flood gauges and other devices that report over MQTT. Their detections open incidents automatically."
                    actions={
                        <>
                            <Button variant="secondary" icon={<Waypoints className="h-4 w-4" />} onClick={() => setZones(true)}>
                                Geofences
                            </Button>
                            {canManage && (
                                <Button variant="primary" icon={<Plus className="h-4 w-4" />} onClick={() => setRegistering(true)}>
                                    Register sensor
                                </Button>
                            )}
                        </>
                    }
                />
            }
        >
            <div className="grid flex-none grid-cols-2 gap-3 px-6 pt-4 lg:grid-cols-4">
                <Stat label="Online" value={`${counts.online} / ${counts.active}`} sub="active sensors reporting" loading={registry.isLoading} icon={<RadioTower className="h-4 w-4" />} />
                <Stat label="Need attention" value={counts.attention} sub="offline, silent or low battery" tone={counts.attention ? 'urgent' : 'default'} loading={registry.isLoading} icon={<TriangleAlert className="h-4 w-4" />} />
                <Stat
                    label="Incidents opened (24 h)"
                    value={formatNumber(summary?.incidents_opened ?? 0)}
                    sub={`${formatNumber(summary?.detections ?? 0)} detections; ${formatNumber(summary?.detections_attached ?? 0)} joined open incidents`}
                    loading={registry.isLoading}
                />
                <Stat
                    label="Rejected messages (24 h)"
                    value={formatNumber(rejectedTotal(summary))}
                    sub={rejectedTotal(summary) ? 'bad signatures, replays, unknown sensors' : 'none'}
                    tone={rejectedTotal(summary) ? 'critical' : 'default'}
                    loading={registry.isLoading}
                    icon={<ShieldAlert className="h-4 w-4" />}
                />
            </div>
            <div className="flex flex-none flex-wrap items-center gap-3 px-6 py-3">
                <Segmented<Filter>
                    size="sm"
                    value={filter}
                    onChange={setFilter}
                    items={[
                        { id: 'all', label: `All (${sensors.length})` },
                        { id: 'attention', label: `Need attention (${counts.attention})` },
                        { id: 'disabled', label: 'Not active' },
                    ]}
                />
                <SearchInput value={query} onChange={setQuery} placeholder="Search sensors" className="w-64" />
            </div>
            {registry.isError ? (
                <ErrorState description={registry.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={rows}
                    getRowId={(s) => s.id}
                    onRowClick={(s) => setSelected(s.id)}
                    selectedId={selected}
                    loading={registry.isLoading}
                    className="flex-1 px-3"
                    empty={
                        <EmptyState
                            icon={<RadioTower className="h-5 w-5" />}
                            title={sensors.length ? 'No sensors match' : 'No sensors registered'}
                            description={sensors.length ? undefined : 'Register a sensor to get its secret and MQTT topics.'}
                        />
                    }
                />
            )}

            <SensorDrawer
                sensor={sensors.find((s) => s.id === selected) ?? null}
                onClose={() => setSelected(null)}
                canManage={canManage}
                onSecret={setCredentials}
                alertHref={(id) => (canAccess(permissions, 'intelligence') ? `/intelligence?alert=${id}` : canAccess(permissions, 'tactical') ? `/tactical?alert=${id}` : null)}
            />
            <RegisterDialog
                open={registering}
                onClose={() => setRegistering(false)}
                classes={registry.data?.device_classes ?? []}
                tenant={registry.data?.tenant ?? ''}
                onRegistered={(c) => {
                    setRegistering(false);
                    setCredentials(c);
                }}
            />
            <SecretDialog credentials={credentials} onClose={() => setCredentials(null)} />
            <GeofencesDrawer open={zones} onClose={() => setZones(false)} canManage={canManage} />
        </Workspace>
    );
}

function RegisterDialog({
    open,
    onClose,
    classes,
    tenant,
    onRegistered,
}: {
    open: boolean;
    onClose: () => void;
    classes: string[];
    tenant: string;
    onRegistered: (c: SensorCredentials) => void;
}) {
    const qc = useQueryClient();
    const empty = { id: '', device_class: 'panic_button', name: '', latitude: '', longitude: '', threshold: '' };
    const [form, setForm] = useState(empty);
    const set = (k: keyof typeof empty) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setForm({ ...form, [k]: e.target.value });

    const lat = num(form.latitude);
    const lon = num(form.longitude);
    const threshold = num(form.threshold);
    const errors = {
        id: form.id && !SENSOR_ID_PATTERN.test(form.id) ? '3–64 lower-case letters, digits, - or _' : null,
        position:
            (lat === null) !== (lon === null)
                ? 'Give both latitude and longitude, or neither'
                : (lat !== null && (Number.isNaN(lat) || lat < -90 || lat > 90)) || (lon !== null && (Number.isNaN(lon) || lon < -180 || lon > 180))
                  ? 'Position out of range'
                  : null,
        threshold: threshold !== null && Number.isNaN(threshold) ? 'Must be a number' : null,
    };
    const valid = form.id && form.name.trim() && !Object.values(errors).some(Boolean);

    const register = useMutation({
        mutationFn: () =>
            request<SensorCredentials>('/api/v1/sensors', {
                method: 'POST',
                body: JSON.stringify({
                    id: form.id,
                    device_class: form.device_class,
                    name: form.name.trim(),
                    latitude: lat,
                    longitude: lon,
                    threshold,
                }),
            }),
        onSuccess: (c) => {
            qc.invalidateQueries({ queryKey: qk.sensors });
            setForm(empty);
            onRegistered(c);
        },
        onError: (e: Error) => toast.error(e.message),
    });

    return (
        <Dialog
            open={open}
            onClose={onClose}
            title="Register sensor"
            description="The sensor gets its own secret. It signs every message with it and uses it to sign in to the broker."
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>
                        Cancel
                    </Button>
                    <Button variant="primary" disabled={!valid} loading={register.isPending} onClick={() => register.mutate()}>
                        Register
                    </Button>
                </>
            }
        >
            <div className="grid grid-cols-2 gap-4">
                <FormField label="Sensor ID" htmlFor="sid" required error={errors.id} hint="Used in its MQTT topics, e.g. lagos-ac-014" className="col-span-2">
                    <Input id="sid" value={form.id} onChange={set('id')} autoComplete="off" spellCheck={false} />
                </FormField>
                <FormField label="Name" htmlFor="sname" required className="col-span-2">
                    <Input id="sname" value={form.name} onChange={set('name')} placeholder="Ikeja junction, north pole" />
                </FormField>
                <FormField label="Type" htmlFor="sclass">
                    <Select id="sclass" value={form.device_class} onChange={set('device_class')}>
                        {(classes.length ? classes : ['panic_button']).map((c) => (
                            <option key={c} value={c}>
                                {humanize(c)}
                            </option>
                        ))}
                    </Select>
                </FormField>
                <FormField label="Tenant" htmlFor="stenant" hint="This deployment’s own; sensors belong to it">
                    <Input id="stenant" value={tenant} readOnly disabled />
                </FormField>
                <FormField label="Latitude" htmlFor="slat" error={errors.position} hint="For fixed sensors; mobile ones send their position">
                    <Input id="slat" inputMode="decimal" value={form.latitude} onChange={set('latitude')} />
                </FormField>
                <FormField label="Longitude" htmlFor="slon">
                    <Input id="slon" inputMode="decimal" value={form.longitude} onChange={set('longitude')} />
                </FormField>
                {THRESHOLD_CLASSES.has(form.device_class) && (
                    <FormField label="Alarm threshold" htmlFor="sthr" error={errors.threshold} hint="A reading at or above this opens an incident" className="col-span-2">
                        <Input id="sthr" inputMode="decimal" value={form.threshold} onChange={set('threshold')} />
                    </FormField>
                )}
            </div>
        </Dialog>
    );
}

function CopyRow({ label, value, secret }: { label: string; value: string; secret?: boolean }) {
    return (
        <div className="space-y-1">
            <div className="text-xs font-medium text-fg-muted">{label}</div>
            <div className="flex items-center gap-2">
                <code className={`min-w-0 flex-1 break-all rounded border border-line bg-raised px-2 py-1.5 font-mono text-xs ${secret ? 'text-fg' : 'text-fg-muted'}`}>{value}</code>
                <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Copy ${label}`}
                    onClick={() => navigator.clipboard?.writeText(value).then(() => toast.success(`${label} copied`))}
                    icon={<Copy className="h-3.5 w-3.5" />}
                />
            </div>
        </div>
    );
}

function SecretDialog({ credentials, onClose }: { credentials: SensorCredentials | null; onClose: () => void }) {
    if (!credentials) return null;
    const s = credentials.sensor;
    return (
        <Dialog
            open
            onClose={onClose}
            size="lg"
            title={`Secret for ${s.name}`}
            footer={
                <Button variant="primary" onClick={onClose}>
                    I have stored the secret
                </Button>
            }
        >
            <div className="space-y-4">
                <Notice tone="warning" title="Shown once">
                    Load this secret onto the device now. It is not shown again; if it is lost, issue a new one.
                </Notice>
                <CopyRow label="Secret" value={credentials.secret} secret />
                <CopyRow label="Broker username" value={credentials.login?.username ?? s.id} />
                {credentials.mqtt?.events && <CopyRow label="Events topic" value={credentials.mqtt.events} />}
                <p className="text-xs text-fg-subtle">
                    The device signs in with a fresh password each time: v1:&lt;unix time&gt;:&lt;HMAC-SHA256 of
                    &quot;mqtt-connect:{s.tenant}:{s.id}:&lt;unix time&gt;&quot; under the secret&gt;. tools/sensor-sim shows how.
                </p>
            </div>
        </Dialog>
    );
}

function SensorDrawer({
    sensor,
    onClose,
    canManage,
    onSecret,
    alertHref,
}: {
    sensor: Sensor | null;
    onClose: () => void;
    canManage: boolean;
    onSecret: (c: SensorCredentials) => void;
    alertHref: (alertId: string) => string | null;
}) {
    const qc = useQueryClient();
    const events = useSensorEvents(sensor?.id);
    const [editing, setEditing] = useState(false);
    const [confirmRotate, setConfirmRotate] = useState(false);
    const [form, setForm] = useState({ name: '', status: 'ACTIVE', threshold: '', asset: '' });
    const isTracker = !!sensor && TRACKER_CLASSES.has(sensor.device_class);
    // The vehicles and vessels a tracker can be fitted to; without access to
    // the fleet the asset's ID is typed instead.
    const assets = useAssets({ enabled: editing && isTracker, retry: false });

    const save = useMutation({
        mutationFn: () => {
            const threshold = num(form.threshold);
            return request<Sensor>(`/api/v1/sensors/${encodeURIComponent(sensor!.id)}`, {
                method: 'PATCH',
                body: JSON.stringify({
                    name: form.name.trim(),
                    status: form.status,
                    ...(threshold !== null && !Number.isNaN(threshold) ? { threshold } : {}),
                    ...(isTracker && form.asset !== (sensor!.asset_id ?? '') ? { asset_id: form.asset.trim() } : {}),
                }),
            });
        },
        onSuccess: () => {
            toast.success('Sensor updated');
            qc.invalidateQueries({ queryKey: qk.sensors });
            setEditing(false);
        },
        onError: (e: Error) => toast.error(e.message),
    });
    const rotate = useMutation({
        mutationFn: () => request<{ secret: string }>(`/api/v1/sensors/${encodeURIComponent(sensor!.id)}/rotate-secret`, { method: 'POST' }),
        onSuccess: (r) => {
            setConfirmRotate(false);
            onSecret({ sensor: sensor!, secret: r.secret, login: { username: sensor!.id, password: '' } });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    if (!sensor) return null;
    const h = sensorHealth(sensor);
    const checkSignature = async (eventId: string) => {
        try {
            const p = await request<SensorProof>(`/api/v1/sensors/${encodeURIComponent(sensor.id)}/events/${encodeURIComponent(eventId)}/proof`);
            if (p.verified) toast.success(`Signature verified: ${p.detail}`, { description: `SHA-256 ${p.envelope_sha256.slice(0, 16)}…` });
            else toast.error(`Signature does not verify: ${p.detail}`);
        } catch (err) {
            toast.error((err as Error).message);
        }
    };
    return (
        <>
            <Drawer
                open
                onClose={onClose}
                title={sensor.name}
                subtitle={<span className="font-mono">{sensor.id}</span>}
                actions={
                    canManage && (
                        <>
                            <Button
                                size="sm"
                                variant="secondary"
                                icon={<Pencil className="h-3.5 w-3.5" />}
                                onClick={() => {
                                    setForm({ name: sensor.name, status: sensor.status, threshold: sensor.threshold?.toString() ?? '', asset: sensor.asset_id ?? '' });
                                    setEditing(true);
                                }}
                            >
                                Edit
                            </Button>
                            <Button size="sm" variant="secondary" icon={<KeyRound className="h-3.5 w-3.5" />} onClick={() => setConfirmRotate(true)}>
                                New secret
                            </Button>
                        </>
                    )
                }
            >
                <div className="space-y-6 p-5">
                    <dl className="grid grid-cols-2 gap-x-4 gap-y-3">
                        <Field label="Connection">
                            <span className="flex items-center gap-2">
                                <LiveDot tone={HEALTH_TONE[h]} pulse={h === 'online'} /> {HEALTH_LABEL[h]}
                            </span>
                        </Field>
                        <Field label="Last message">{sensor.last_seen_at ? formatDateTime(sensor.last_seen_at) : 'Never'}</Field>
                        <Field label="Type">{humanize(sensor.device_class)}</Field>
                        <Field label="Status">{humanize(sensor.status)}</Field>
                        <Field label="Position" mono>
                            {sensor.latitude != null && sensor.longitude != null ? `${sensor.latitude.toFixed(5)}, ${sensor.longitude.toFixed(5)}` : 'Sent with each event'}
                        </Field>
                        <Field label="Tenant" mono>
                            {sensor.tenant}
                        </Field>
                        <Field label="Battery">{sensor.battery_pct != null ? `${sensor.battery_pct}%` : '—'}</Field>
                        <Field label="Signal">{sensor.signal_dbm != null ? `${sensor.signal_dbm} dBm` : '—'}</Field>
                        {sensor.threshold != null && (
                            <Field label="Threshold" className="col-span-2">
                                {sensor.threshold}
                                {sensor.armed ? ' · armed' : ' · reported; re-arms when the reading falls 10% below'}
                            </Field>
                        )}
                        {sensor.firmware && <Field label="Firmware">{sensor.firmware}</Field>}
                        {TRACKER_CLASSES.has(sensor.device_class) && (
                            <Field label="Fitted to" mono className="col-span-2">
                                {sensor.asset_id ?? 'No vehicle or vessel linked'}
                            </Field>
                        )}
                    </dl>

                    <div>
                        <h3 className="mb-2 text-sm font-semibold text-fg">Recent detections</h3>
                        {events.isError ? (
                            <ErrorState description={events.error.message} />
                        ) : (events.data ?? []).length === 0 ? (
                            <p className="text-sm text-fg-subtle">{events.isLoading ? 'Loading…' : 'Nothing received yet.'}</p>
                        ) : (
                            <ul className="divide-y divide-line rounded border border-line">
                                {(events.data ?? []).map((e) => {
                                    const href = e.alert_id ? alertHref(e.alert_id) : null;
                                    return (
                                        <li key={e.event_id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
                                            <div className="min-w-0">
                                                <div className="text-fg">{humanize(e.kind.replace('.', ' '))}</div>
                                                <div className="text-xs text-fg-subtle">
                                                    {formatDateTime(e.observed_at, { seconds: true })}
                                                    {e.confidence != null && ` · confidence ${e.confidence.toFixed(2)}`}
                                                    {e.value != null && ` · ${e.value}${e.unit ? ` ${e.unit}` : ''}`}
                                                </div>
                                            </div>
                                            <button
                                                type="button"
                                                className="flex-none text-xs text-fg-subtle hover:text-fg hover:underline"
                                                onClick={() => checkSignature(e.event_id)}
                                            >
                                                Check signature
                                            </button>
                                            {e.alert_id &&
                                                (href ? (
                                                    <Link href={href} className="flex-none text-xs font-medium text-accent hover:underline">
                                                        Incident {e.alert_id.slice(0, 8)}
                                                    </Link>
                                                ) : (
                                                    <Badge tone="info">Incident {e.alert_id.slice(0, 8)}</Badge>
                                                ))}
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </div>
                </div>
            </Drawer>

            <Dialog
                open={editing}
                onClose={() => setEditing(false)}
                title={`Edit ${sensor.name}`}
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setEditing(false)}>
                            Cancel
                        </Button>
                        <Button variant="primary" disabled={!form.name.trim()} loading={save.isPending} onClick={() => save.mutate()}>
                            Save
                        </Button>
                    </>
                }
            >
                <div className="space-y-4">
                    <FormField label="Name" htmlFor="ename" required>
                        <Input id="ename" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
                    </FormField>
                    <FormField label="Status" htmlFor="estatus" hint="A sensor that is not active is refused by the broker and its messages are discarded.">
                        <Select id="estatus" value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
                            <option value="ACTIVE">Active</option>
                            <option value="DISABLED">Disabled</option>
                            <option value="RETIRED">Retired</option>
                        </Select>
                    </FormField>
                    {(THRESHOLD_CLASSES.has(sensor.device_class) || sensor.threshold != null) && (
                        <FormField label="Alarm threshold" htmlFor="ethr" hint="Changing it re-arms the sensor and is sent to the device.">
                            <Input id="ethr" inputMode="decimal" value={form.threshold} onChange={(e) => setForm({ ...form, threshold: e.target.value })} />
                        </FormField>
                    )}
                    {isTracker && (
                        <FormField label="Fitted to" htmlFor="easset" hint="The vehicle or vessel this tracker moves on the map.">
                            {assets.isSuccess ? (
                                <Select id="easset" value={form.asset} onChange={(e) => setForm({ ...form, asset: e.target.value })}>
                                    <option value="">None</option>
                                    {assets.data.map((a) => (
                                        <option key={a.id} value={a.id}>
                                            {a.call_sign ? `${a.call_sign} · ` : ''}
                                            {a.name}
                                        </option>
                                    ))}
                                </Select>
                            ) : (
                                <Input id="easset" placeholder="Asset ID" value={form.asset} onChange={(e) => setForm({ ...form, asset: e.target.value })} />
                            )}
                        </FormField>
                    )}
                </div>
            </Dialog>

            <Dialog
                open={confirmRotate}
                onClose={() => setConfirmRotate(false)}
                size="sm"
                title="Issue a new secret?"
                description="The current secret stops working at once. The device cannot connect or report until the new secret is loaded onto it."
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setConfirmRotate(false)}>
                            Cancel
                        </Button>
                        <Button variant="danger" loading={rotate.isPending} onClick={() => rotate.mutate()}>
                            Issue new secret
                        </Button>
                    </>
                }
            />
        </>
    );
}

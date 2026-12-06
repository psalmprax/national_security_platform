'use client';

import React, { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Plus, Trash2, Waypoints } from 'lucide-react';
import { qk, request, useGeofences } from '@/lib/queries';
import { Geofence, GeofenceForm, geofenceBody } from '@/lib/sensors';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { FormField, Input, Select, Textarea } from '@/components/ui/form';
import { Dialog, Drawer } from '@/components/ui/overlay';

const KIND_LABEL: Record<Geofence['kind'], string> = { KEEP_IN: 'Must stay inside', KEEP_OUT: 'Must stay out' };

const EMPTY: GeofenceForm = { name: '', kind: 'KEEP_OUT', shape: 'circle', lat: '', lon: '', radius: '500', geojson: '', sensors: '' };

export function GeofencesDrawer({ open, onClose, canManage }: { open: boolean; onClose: () => void; canManage: boolean }) {
    const qc = useQueryClient();
    const zones = useGeofences({ enabled: open });
    const [adding, setAdding] = useState(false);
    const [form, setForm] = useState<GeofenceForm>(EMPTY);
    const [error, setError] = useState<string | null>(null);
    const set = (k: keyof GeofenceForm) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) =>
        setForm({ ...form, [k]: e.target.value });

    const create = useMutation({
        mutationFn: (body: Record<string, unknown>) => request<Geofence>('/api/v1/geofences', { method: 'POST', body: JSON.stringify(body) }),
        onSuccess: () => {
            toast.success('Geofence added');
            qc.invalidateQueries({ queryKey: qk.geofences });
            setAdding(false);
            setForm(EMPTY);
        },
        onError: (e: Error) => setError(e.message),
    });
    const remove = useMutation({
        mutationFn: (id: string) => request(`/api/v1/geofences/${id}`, { method: 'DELETE' }),
        onSuccess: () => {
            toast.success('Geofence removed');
            qc.invalidateQueries({ queryKey: qk.geofences });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    if (!open) return null;
    const list = zones.data ?? [];
    return (
        <>
            <Drawer
                open
                onClose={onClose}
                title="Geofences"
                subtitle="Zones trackers must stay in or out of. A breach opens an incident once, when it happens."
                actions={
                    canManage && (
                        <Button size="sm" variant="primary" icon={<Plus className="h-3.5 w-3.5" />} onClick={() => setAdding(true)}>
                            Add zone
                        </Button>
                    )
                }
            >
                <div className="p-5">
                    {zones.isError ? (
                        <ErrorState description={zones.error.message} />
                    ) : list.length === 0 ? (
                        <EmptyState
                            icon={<Waypoints className="h-5 w-5" />}
                            title={zones.isLoading ? 'Loading…' : 'No geofences'}
                            description="Add a zone around a port, a border crossing or a convoy route."
                        />
                    ) : (
                        <ul className="divide-y divide-line rounded border border-line">
                            {list.map((g) => (
                                <li key={g.id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
                                    <div className="min-w-0">
                                        <div className="truncate font-medium text-fg">{g.name}</div>
                                        <div className="text-xs text-fg-subtle">
                                            {g.sensor_ids?.length ? `${g.sensor_ids.length} tracker${g.sensor_ids.length > 1 ? 's' : ''}` : 'Every tracker'} · added{' '}
                                            {formatDateTime(g.created_at)}
                                        </div>
                                    </div>
                                    <Badge tone={g.kind === 'KEEP_OUT' ? 'critical' : 'info'}>{KIND_LABEL[g.kind]}</Badge>
                                    {canManage && (
                                        <Button
                                            size="sm"
                                            variant="ghost"
                                            aria-label={`Remove ${g.name}`}
                                            icon={<Trash2 className="h-3.5 w-3.5" />}
                                            loading={remove.isPending && remove.variables === g.id}
                                            onClick={() => remove.mutate(g.id)}
                                        />
                                    )}
                                </li>
                            ))}
                        </ul>
                    )}
                </div>
            </Drawer>
            <Dialog
                open={adding}
                onClose={() => setAdding(false)}
                title="Add a geofence"
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setAdding(false)}>
                            Cancel
                        </Button>
                        <Button
                            variant="primary"
                            loading={create.isPending}
                            onClick={() => {
                                const r = geofenceBody(form);
                                setError(r.error ?? null);
                                if (r.body) create.mutate(r.body);
                            }}
                        >
                            Add
                        </Button>
                    </>
                }
            >
                <div className="grid grid-cols-2 gap-4">
                    <FormField label="Name" htmlFor="gname" required className="col-span-2">
                        <Input id="gname" value={form.name} onChange={set('name')} placeholder="Apapa port" />
                    </FormField>
                    <FormField label="Rule" htmlFor="gkind">
                        <Select id="gkind" value={form.kind} onChange={set('kind')}>
                            <option value="KEEP_OUT">Must stay out</option>
                            <option value="KEEP_IN">Must stay inside</option>
                        </Select>
                    </FormField>
                    <FormField label="Shape" htmlFor="gshape">
                        <Select id="gshape" value={form.shape} onChange={set('shape')}>
                            <option value="circle">Circle</option>
                            <option value="polygon">Polygon (GeoJSON)</option>
                        </Select>
                    </FormField>
                    {form.shape === 'circle' ? (
                        <>
                            <FormField label="Centre latitude" htmlFor="glat">
                                <Input id="glat" inputMode="decimal" value={form.lat} onChange={set('lat')} />
                            </FormField>
                            <FormField label="Centre longitude" htmlFor="glon">
                                <Input id="glon" inputMode="decimal" value={form.lon} onChange={set('lon')} />
                            </FormField>
                            <FormField label="Radius (m)" htmlFor="grad" className="col-span-2">
                                <Input id="grad" inputMode="numeric" value={form.radius} onChange={set('radius')} />
                            </FormField>
                        </>
                    ) : (
                        <FormField label="Area" htmlFor="ggeo" hint="A GeoJSON Polygon or MultiPolygon, or a Feature holding one" className="col-span-2">
                            <Textarea id="ggeo" rows={6} value={form.geojson} onChange={set('geojson')} className="font-mono text-xs" />
                        </FormField>
                    )}
                    <FormField label="Trackers" htmlFor="gsens" hint="Sensor IDs separated by commas; leave empty for every tracker" className="col-span-2">
                        <Input id="gsens" value={form.sensors} onChange={set('sensors')} />
                    </FormField>
                    {error && <p className="col-span-2 text-sm text-critical">{error}</p>}
                </div>
            </Dialog>
        </>
    );
}

/** Sharing incidents with partner deployments (core-api internal/exchange). */
import { useQuery } from '@tanstack/react-query';
import { ApiError, request } from './queries';

export interface Partner {
    id: string;
    code: string;
    country: string;
    name: string;
    url: string;
    public_key: string;
    max_classification: string;
    active: boolean;
    created_at: string;
}

export interface PartnerDirectory {
    peers: Partner[];
    self: { code: string; country: string; name: string };
    public_key: string;
}

export interface IncidentShare {
    id: string;
    peer: string;
    peer_name: string;
    status: 'PENDING' | 'SENT' | 'FAILED' | string;
    attempts: number;
    last_error?: string;
    sent_at?: string | null;
    ack_status?: string;
    ack_note?: string;
    acked_at?: string | null;
    created_at: string;
}

export interface PartnerIncident {
    id: string;
    peer: string;
    peer_name: string;
    peer_country: string;
    ref: string;
    alert_type: string;
    priority: string;
    classification: string;
    occurred_at: string;
    latitude?: number | null;
    longitude?: number | null;
    precision_m: number;
    place?: string;
    note?: string;
    status: 'NEW' | 'ACKNOWLEDGED' | 'CLOSED' | string;
    received_at: string;
    acked_at?: string | null;
}

export function usePartners(enabled = true) {
    return useQuery<PartnerDirectory, ApiError>({
        queryKey: ['exchange', 'peers'],
        queryFn: () => request<PartnerDirectory>('/api/v1/exchange/peers'),
        enabled,
        retry: false,
    });
}

export function usePartnerIncidents(enabled = true) {
    return useQuery<PartnerIncident[], ApiError>({
        queryKey: ['exchange', 'received'],
        queryFn: async () => (await request<{ received: PartnerIncident[] }>('/api/v1/exchange/received')).received ?? [],
        enabled,
        refetchInterval: 15_000,
        retry: false,
    });
}

export function useIncidentShares(alertId: string | null | undefined, enabled = true) {
    return useQuery<IncidentShare[], ApiError>({
        queryKey: ['exchange', 'shares', alertId],
        queryFn: async () => (await request<{ shares: IncidentShare[] }>(`/api/v1/alerts/${alertId}/shares`)).shares ?? [],
        enabled: enabled && !!alertId,
        refetchInterval: 10_000,
        retry: false,
    });
}

/** The partner to suggest for an incident: the one for the country it happened in, if any. */
export function suggestedPartner(peers: readonly Partner[], countryCode?: string | null): Partner | undefined {
    if (!countryCode) return undefined;
    return peers.find((p) => p.country.toUpperCase() === countryCode.toUpperCase());
}

/** Plain words for where a share stands. */
export function shareState(s: Pick<IncidentShare, 'status' | 'ack_status' | 'attempts'>): string {
    if (s.ack_status === 'CLOSED') return 'Closed by the partner';
    if (s.ack_status === 'ACKNOWLEDGED') return 'Acknowledged by the partner';
    if (s.status === 'SENT') return 'Delivered';
    if (s.status === 'FAILED') return 'Refused by the partner';
    return s.attempts > 0 ? `Retrying (${s.attempts} attempts)` : 'Sending';
}

const CODE = /^[a-z][a-z0-9-]{1,15}$/;

/** Checks the "add a partner" form and builds its request. */
export function partnerRequest(f: { code: string; country: string; name: string; url: string; public_key: string; max_classification: string }): {
    body?: Record<string, string>;
    error?: string;
} {
    const code = f.code.trim();
    const country = f.country.trim().toUpperCase();
    const url = f.url.trim().replace(/\/+$/, '');
    if (!CODE.test(code)) return { error: "The partner's code is its tenant code, e.g. tg" };
    if (!/^[A-Z]{2}$/.test(country)) return { error: 'Country is a two-letter code, e.g. TG' };
    if (!/^https?:\/\/[^/\s]+/.test(url)) return { error: "The partner's API address, e.g. https://api.tg.example.org" };
    if (!/^[A-Za-z0-9+/]{43}=$/.test(f.public_key.trim())) return { error: "Paste the partner's public key (44 characters, from its identity page)" };
    return { body: { code, country, name: f.name.trim() || code, url, public_key: f.public_key.trim(), max_classification: f.max_classification } };
}

/**
 * Public warnings (CAP 1.2 vocabulary): the form an operator fills in, and
 * turning it into the API's request.
 */

export interface PublicWarning {
    id: string;
    identifier: string;
    sender: string;
    sent: string;
    status: string;
    msg_type: string;
    category: string[];
    event: string;
    response_type?: string[] | null;
    urgency: string;
    severity: string;
    certainty: string;
    sender_name?: string;
    headline?: string;
    description?: string;
    instruction?: string;
    expires: string;
    area_desc: string;
    source: 'LOCAL' | 'CAP' | string;
    source_url?: string;
    cancelled_at?: string | null;
    delivered_count: number;
    created_at: string;
}

export const SEVERITIES = ['Extreme', 'Severe', 'Moderate', 'Minor'] as const;
export const URGENCIES = ['Immediate', 'Expected', 'Future'] as const;
export const CERTAINTIES = ['Observed', 'Likely', 'Possible'] as const;
export const CATEGORIES: Record<string, string> = {
    Safety: 'Public safety',
    Security: 'Security (crime, unrest, terrorism)',
    Met: 'Weather',
    Geo: 'Earthquake, landslide, volcano',
    Fire: 'Fire',
    Health: 'Health',
    Env: 'Environment, pollution',
    Transport: 'Transport',
    Infra: 'Infrastructure, utilities',
    CBRNE: 'Chemical, biological, radiological',
    Rescue: 'Rescue',
    Other: 'Other',
};
export const RESPONSES: Record<string, string> = {
    '': 'No specific action',
    Shelter: 'Take shelter',
    Evacuate: 'Evacuate',
    Avoid: 'Avoid the area',
    Prepare: 'Prepare',
    Monitor: 'Stay informed',
    AllClear: 'All clear',
};

export type WhereKind = 'areas' | 'circle' | 'country';

export interface WarningForm {
    event: string;
    category: string;
    severity: string;
    urgency: string;
    certainty: string;
    response: string;
    headline: string;
    description: string;
    instruction: string;
    hours: string;
    where: WhereKind;
    areas: string[];
    lat: string;
    lon: string;
    radiusKm: string;
    exercise: boolean;
    relatedAlertId?: string;
}

export const EMPTY_WARNING: WarningForm = {
    event: '',
    category: 'Safety',
    severity: 'Severe',
    urgency: 'Immediate',
    certainty: 'Observed',
    response: '',
    headline: '',
    description: '',
    instruction: '',
    hours: '6',
    where: 'areas',
    areas: [],
    lat: '',
    lon: '',
    radiusKm: '5',
    exercise: false,
};

/** Builds the request for POST /api/v1/warnings, or says what is missing. */
export function warningRequest(f: WarningForm): { body?: Record<string, unknown>; error?: string } {
    const headline = f.headline.trim();
    const event = f.event.trim();
    if (!event) return { error: 'Say what the warning is about' };
    if (!headline) return { error: 'Write a headline: it is what phones show first' };
    if (headline.length > 160) return { error: 'Keep the headline under 160 characters' };
    const hours = Number(f.hours);
    if (!Number.isInteger(hours) || hours < 1 || hours > 168) return { error: 'A warning lasts 1 to 168 hours' };
    const body: Record<string, unknown> = {
        event,
        category: f.category,
        severity: f.severity,
        urgency: f.urgency,
        certainty: f.certainty,
        headline,
        description: f.description.trim(),
        instruction: f.instruction.trim(),
        expires_in_hours: hours,
        status: f.exercise ? 'Exercise' : 'Actual',
    };
    if (f.response) body.response_type = f.response;
    if (f.relatedAlertId) body.related_alert_id = f.relatedAlertId;
    switch (f.where) {
        case 'country':
            body.whole_country = true;
            break;
        case 'areas':
            if (f.areas.length === 0) return { error: 'Choose at least one area' };
            body.areas = f.areas;
            break;
        case 'circle': {
            const lat = Number(f.lat);
            const lon = Number(f.lon);
            const radius_km = Number(f.radiusKm);
            if (!f.lat.trim() || !f.lon.trim() || !Number.isFinite(lat) || !Number.isFinite(lon) || Math.abs(lat) > 90 || Math.abs(lon) > 180) {
                return { error: 'The centre must be a latitude and longitude' };
            }
            if (!Number.isFinite(radius_km) || radius_km <= 0 || radius_km > 1000) return { error: 'Radius must be between 0 and 1000 km' };
            body.circle = { lat, lon, radius_km };
            break;
        }
    }
    return { body };
}

/** A warning is in force until it expires or is withdrawn. */
export function warningActive(w: Pick<PublicWarning, 'expires' | 'cancelled_at'>, now = Date.now()): boolean {
    return !w.cancelled_at && Date.parse(w.expires) > now;
}

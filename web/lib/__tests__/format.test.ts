import {
    classificationKey,
    formatBitRate,
    formatBytes,
    formatClock,
    formatCoord,
    formatDate,
    formatDateTime,
    formatDistance,
    formatDuration,
    formatMs,
    formatNumber,
    formatPercent,
    getDisplayTimeZone,
    humanize,
    priorityKey,
    setDisplayTimeZone,
    shortId,
    statusTone,
    timeAgo,
    zoneLabel,
} from '../format';

describe('priorityKey', () => {
    it('maps backend priority classes onto three tiers', () => {
        expect(priorityKey('CRITICAL')).toBe('CRITICAL');
        expect(priorityKey('URGENT')).toBe('URGENT');
        expect(priorityKey('ROUTINE')).toBe('ROUTINE');
    });
    it('accepts legacy and mission priorities, any casing or spacing', () => {
        expect(priorityKey('IMMEDIATE')).toBe('CRITICAL');
        expect(priorityKey('high')).toBe('URGENT');
        expect(priorityKey(' low ')).toBe('ROUTINE');
        expect(priorityKey('Medium')).toBe('ROUTINE');
    });
    it('marks unknown values as unrated rather than guessing', () => {
        expect(priorityKey('')).toBe('UNKNOWN');
        expect(priorityKey(undefined)).toBe('UNKNOWN');
        expect(priorityKey('SEVERE')).toBe('UNKNOWN');
    });
});

describe('classificationKey', () => {
    it('normalises spaced and lower-case levels', () => {
        expect(classificationKey('TOP SECRET')).toBe('TOP_SECRET');
        expect(classificationKey('secret')).toBe('SECRET');
    });
    it('defaults to unclassified for missing or unknown values', () => {
        expect(classificationKey(null)).toBe('UNCLASSIFIED');
        expect(classificationKey('COSMIC')).toBe('UNCLASSIFIED');
    });
});

describe('statusTone', () => {
    it('gives danger tones to failures and success to completions', () => {
        expect(statusTone('FAILED')).toBe('danger');
        expect(statusTone('completed')).toBe('success');
        expect(statusTone('EN ROUTE')).toBe('info');
        expect(statusTone('whatever')).toBe('neutral');
    });
});

describe('formatting', () => {
    it('humanizes enum values', () => {
        expect(humanize('ARMED_ROBBERY')).toBe('Armed robbery');
        expect(humanize('')).toBe('—');
    });
    it('formats coordinates with hemispheres', () => {
        expect(formatCoord(9.0765, 7.3986)).toBe('9.0765°N 7.3986°E');
        expect(formatCoord(-1.5, -0.25)).toBe('1.5000°S 0.2500°W');
        expect(formatCoord(undefined, 1)).toBe('—');
    });
    it('formats distances in metres and kilometres', () => {
        expect(formatDistance(850)).toBe('850 m');
        expect(formatDistance(2400)).toBe('2.4 km');
        expect(formatDistance(23_000)).toBe('23 km');
    });
    it('formats percentages and guards against NaN', () => {
        expect(formatPercent(26.4)).toBe('26%');
        expect(formatPercent(NaN)).toBe('—');
    });
    it('shortens UUIDs to 8 upper-case characters', () => {
        expect(shortId('aeb57244-4268-4410-b1ec-c979824ac5fd')).toBe('AEB57244');
    });
});

describe('timeAgo', () => {
    const now = Date.parse('2026-11-30T12:00:00Z');
    it('produces compact relative times', () => {
        expect(timeAgo('2026-11-30T11:59:30Z', now)).toBe('30s ago');
        expect(timeAgo('2026-11-30T11:15:00Z', now)).toBe('45m ago');
        expect(timeAgo('2026-11-30T02:00:00Z', now)).toBe('10h ago');
        expect(timeAgo('2026-11-25T12:00:00Z', now)).toBe('5d ago');
    });
    it('handles invalid and future dates', () => {
        expect(timeAgo('not a date', now)).toBe('—');
        expect(timeAgo('2026-11-30T12:05:00Z', now)).toBe('just now');
    });
});

describe("dates in the deployment's time zone", () => {
    const t = '2026-12-01T05:12:44Z'; // 06:12:44 in Lagos, 08:12:44 in Nairobi
    beforeEach(() => setDisplayTimeZone('Africa/Lagos'));
    afterAll(() => setDisplayTimeZone(undefined));
    it('formats date and time, with seconds on request', () => {
        expect(formatDateTime(t)).toBe('01 Dec 2026, 06:12');
        expect(formatDateTime(t, { seconds: true })).toBe('01 Dec 2026, 06:12:44');
        expect(formatDate(t)).toBe('01 Dec 2026');
        expect(formatClock(new Date(t), 'UTC')).toBe('05:12:44');
    });
    it('shows a dash for missing or invalid dates', () => {
        expect(formatDateTime(null)).toBe('—');
        expect(formatDate('not a date')).toBe('—');
    });
    it("follows another country's zone, and ignores zones the browser does not know", () => {
        setDisplayTimeZone('Africa/Nairobi');
        expect(getDisplayTimeZone()).toBe('Africa/Nairobi');
        expect(formatDateTime(t)).toBe('01 Dec 2026, 08:12');
        expect(formatClock(new Date(t))).toBe('08:12:44');
        setDisplayTimeZone('Mars/Olympus_Mons');
        expect(getDisplayTimeZone()).toBeUndefined();
    });
    it('names the zone', () => {
        expect(zoneLabel('UTC', new Date(t))).toBe('UTC');
        expect(zoneLabel('Africa/Lagos', new Date(t))).toMatch(/GMT\+1|WAT/);
        expect(zoneLabel('Not/AZone')).toBe('Local');
    });
});

describe('units', () => {
    it('formats bit rates', () => {
        expect(formatBitRate(950)).toBe('950 bps');
        expect(formatBitRate(5_200_000)).toBe('5.2 Mbps');
        expect(formatBitRate(42_000_000)).toBe('42 Mbps');
        expect(formatBitRate(NaN)).toBe('—');
    });
    it('formats byte sizes', () => {
        expect(formatBytes(512)).toBe('512 B');
        expect(formatBytes(3.2 * 1024 ** 3)).toBe('3.2 GB');
        expect(formatBytes(undefined)).toBe('—');
    });
    it('formats milliseconds', () => {
        expect(formatMs(0.25)).toBe('0.25 ms');
        expect(formatMs(42.4)).toBe('42 ms');
        expect(formatMs(1300)).toBe('1.3 s');
        expect(formatMs(null)).toBe('—');
    });
    it('formats durations', () => {
        expect(formatDuration(45)).toBe('45 s');
        expect(formatDuration(180)).toBe('3 min');
        expect(formatDuration(9000)).toBe('2.5 h');
        expect(formatDuration(undefined)).toBe('—');
    });
    it('formats plain numbers with fixed digits', () => {
        expect(formatNumber(1234.5, 1)).toBe('1,234.5');
        expect(formatNumber(null)).toBe('—');
        expect(formatPercent(12.345, 1)).toBe('12.3%');
    });
});

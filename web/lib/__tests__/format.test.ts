import {
    classificationKey,
    formatCoord,
    formatDistance,
    formatPercent,
    humanize,
    priorityKey,
    shortId,
    statusTone,
    timeAgo,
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

import { partnerRequest, shareState, suggestedPartner, Partner } from '../exchange';

const tg: Partner = { id: '1', code: 'tg', country: 'TG', name: 'Togo', url: 'https://tg', public_key: 'k', max_classification: 'CONFIDENTIAL', active: true, created_at: '' };

describe('exchange helpers', () => {
    it('suggests the partner of the country an incident happened in', () => {
        expect(suggestedPartner([tg], 'tg')?.code).toBe('tg');
        expect(suggestedPartner([tg], 'BF')).toBeUndefined();
        expect(suggestedPartner([tg], null)).toBeUndefined();
    });

    it('says where a share stands', () => {
        expect(shareState({ status: 'PENDING', attempts: 0 })).toBe('Sending');
        expect(shareState({ status: 'PENDING', attempts: 3 })).toMatch(/Retrying/);
        expect(shareState({ status: 'SENT', attempts: 1 })).toBe('Delivered');
        expect(shareState({ status: 'SENT', attempts: 1, ack_status: 'ACKNOWLEDGED' })).toMatch(/Acknowledged/);
        expect(shareState({ status: 'SENT', attempts: 1, ack_status: 'CLOSED' })).toMatch(/Closed/);
        expect(shareState({ status: 'FAILED', attempts: 1 })).toMatch(/Refused/);
    });

    it('checks a new partner', () => {
        const key = 'A'.repeat(43) + '=';
        const ok = { code: 'tg', country: 'tg', name: '', url: 'https://api.tg.example.org/', public_key: key, max_classification: 'CONFIDENTIAL' };
        expect(partnerRequest(ok).body).toEqual({ code: 'tg', country: 'TG', name: 'tg', url: 'https://api.tg.example.org', public_key: key, max_classification: 'CONFIDENTIAL' });
        expect(partnerRequest({ ...ok, code: 'Togo' }).error).toMatch(/code/);
        expect(partnerRequest({ ...ok, country: 'TGO' }).error).toMatch(/two-letter/);
        expect(partnerRequest({ ...ok, url: 'tg.example.org' }).error).toMatch(/address/);
        expect(partnerRequest({ ...ok, public_key: 'short' }).error).toMatch(/public key/);
    });
});

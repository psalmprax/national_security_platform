import { fireEvent, render, screen } from '@testing-library/react';
import { Segmented, Tabs } from './tabs';

describe('Tabs', () => {
    const items = [
        { id: 'alerts', label: 'Alerts' },
        { id: 'missions', label: 'Missions' },
    ];

    it('uses roving focus and selects the next tab with arrow keys', () => {
        const onChange = jest.fn();
        render(<Tabs items={items} value="alerts" onChange={onChange} />);

        const alerts = screen.getByRole('tab', { name: 'Alerts' });
        const missions = screen.getByRole('tab', { name: 'Missions' });
        expect(alerts.getAttribute('tabindex')).toBe('0');
        expect(missions.getAttribute('tabindex')).toBe('-1');

        fireEvent.keyDown(alerts, { key: 'ArrowRight' });

        expect(onChange).toHaveBeenCalledWith('missions');
        expect(document.activeElement).toBe(missions);
    });
});

describe('Segmented', () => {
    const items = [
        { id: 'all', label: 'All' },
        { id: 'critical', label: 'Critical' },
    ];

    it('uses roving focus and selects the next option with arrow keys', () => {
        const onChange = jest.fn();
        render(<Segmented items={items} value="all" onChange={onChange} />);

        const all = screen.getByRole('radio', { name: 'All' });
        const critical = screen.getByRole('radio', { name: 'Critical' });
        expect(all.getAttribute('tabindex')).toBe('0');
        expect(critical.getAttribute('tabindex')).toBe('-1');

        fireEvent.keyDown(all, { key: 'ArrowDown' });

        expect(onChange).toHaveBeenCalledWith('critical');
        expect(document.activeElement).toBe(critical);
    });
});

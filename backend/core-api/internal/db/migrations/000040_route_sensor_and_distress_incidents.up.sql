-- Send incident types that no agency received to the agencies that respond
-- to them, by agency type. Sensor incidents (GUNFIRE, PANIC, OFFICER_DOWN,
-- HAZMAT, EARTHQUAKE, INTRUSION) and distress reports (SOS, DURESS) were not
-- mapped to any agency, so they never appeared in an agency portal.
INSERT INTO agency_alert_types (agency_id, alert_type)
SELECT a.id, t.alert_type
FROM agencies a
JOIN (VALUES
    ('POLICE', 'GUNFIRE'), ('MILITARY', 'GUNFIRE'),
    ('POLICE', 'PANIC'),
    ('POLICE', 'OFFICER_DOWN'),
    ('POLICE', 'INTRUSION'),
    ('POLICE', 'SOS'), ('POLICE', 'DURESS'),
    ('FIRE', 'HAZMAT'), ('DISASTER', 'HAZMAT'),
    ('DISASTER', 'EARTHQUAKE'), ('FIRE', 'EARTHQUAKE'),
    ('FIRE', 'FIRE'),
    ('DISASTER', 'FLOOD')
) AS t (agency_type, alert_type) ON upper(a.type) = t.agency_type
ON CONFLICT (agency_id, alert_type) DO NOTHING;

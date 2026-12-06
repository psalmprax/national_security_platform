-- Quarantine and remove known demonstration fixtures introduced by legacy
-- migrations 000009, 000010, 000011, 000013 and 000014.
--
-- This migration is deliberately narrow: it targets only fixed fixture IDs,
-- fixture phone numbers, fixture hardware IDs and fixture asset names. It
-- does not truncate operational tables or delete agencies/state geography.
-- Demo users are retained as rejected records to preserve foreign-key history.

UPDATE users
SET status = 'REJECTED', password_hash = NULL
WHERE phone_number IN (
  '+2348000000001', '+2348000000002', '+2348000000003',
  '+2348000000004', '+2348000000101', '+2348000000103'
);

DELETE FROM agency_personnel
WHERE user_id IN (
  '00000000-0000-0000-0000-000000000001',
  '00000000-0000-0000-0000-000000000002',
  '00000000-0000-0000-0000-000000000003',
  '00000000-0000-0000-0000-000000000004',
  '00000000-0000-0000-0000-000000000005'
);

DELETE FROM devices
WHERE hwid IN (
  'TACTICAL-DEV-001', 'CYBER-STATION-01',
  'HW-KANO-EMIR-01', 'HW-OFFICER-MUSA-01'
);

DELETE FROM corroborations
WHERE alert_id IN (
  '4b23dadc-da14-4eb4-9944-55b2a1c31d3f',
  '5c34ebe1-eb25-5fc5-0055-66c3b2d42e40',
  '6d45fcf2-fc36-6fd6-1166-77d4c3e53f51',
  '7e560df3-0d47-7fe7-2277-88e5d4f64062'
);

DELETE FROM media_attachments
WHERE alert_id IN (
  '4b23dadc-da14-4eb4-9944-55b2a1c31d3f',
  '5c34ebe1-eb25-5fc5-0055-66c3b2d42e40',
  '6d45fcf2-fc36-6fd6-1166-77d4c3e53f51'
);

DELETE FROM missions
WHERE alert_id IN (
  '4b23dadc-da14-4eb4-9944-55b2a1c31d3f',
  '5c34ebe1-eb25-5fc5-0055-66c3b2d42e40',
  '6d45fcf2-fc36-6fd6-1166-77d4c3e53f51'
) OR asset_id IN (
  SELECT id FROM assets WHERE (agency_id, name) IN (
    ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'Eagle Patrol Alpha'),
    ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'FOB Konduga'),
    ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'Air Support Bravo'),
    ('b1eebc99-9c0b-4ef8-bb6d-6bb9bd380a12', 'QRT Maiduguri'),
    ('b1eebc99-9c0b-4ef8-bb6d-6bb9bd380a12', 'SARS Team 1'),
    ('c2eebc99-9c0b-4ef8-bb6d-6bb9bd380a13', 'Cyber Response Team 1'),
    ('c2eebc99-9c0b-4ef8-bb6d-6bb9bd380a13', 'Tactical Squad FCT'),
    ('d3eebc99-9c0b-4ef8-bb6d-6bb9bd380a14', 'Marine Patrol Delta'),
    ('d3eebc99-9c0b-4ef8-bb6d-6bb9bd380a14', 'Drone Surv Unit')
  )
);

DELETE FROM alerts
WHERE id IN (
  '4b23dadc-da14-4eb4-9944-55b2a1c31d3f',
  '5c34ebe1-eb25-5fc5-0055-66c3b2d42e40',
  '6d45fcf2-fc36-6fd6-1166-77d4c3e53f51'
);

DELETE FROM assets
WHERE (agency_id, name) IN (
  ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'Eagle Patrol Alpha'),
  ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'FOB Konduga'),
  ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 'Air Support Bravo'),
  ('b1eebc99-9c0b-4ef8-bb6d-6bb9bd380a12', 'QRT Maiduguri'),
  ('b1eebc99-9c0b-4ef8-bb6d-6bb9bd380a12', 'SARS Team 1'),
  ('c2eebc99-9c0b-4ef8-bb6d-6bb9bd380a13', 'Cyber Response Team 1'),
  ('c2eebc99-9c0b-4ef8-bb6d-6bb9bd380a13', 'Tactical Squad FCT'),
  ('d3eebc99-9c0b-4ef8-bb6d-6bb9bd380a14', 'Marine Patrol Delta'),
  ('d3eebc99-9c0b-4ef8-bb6d-6bb9bd380a14', 'Drone Surv Unit')
);

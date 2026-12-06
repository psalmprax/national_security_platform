-- Give the new sensor permissions to the built-in roles that already exist.
-- New installs get them from the role defaults in core-api instead.
INSERT INTO rbac_role_permissions (role_name, permission)
SELECT name, 'sensors.read' FROM rbac_roles WHERE name IN ('SYSTEM_ADMIN', 'TACTICAL_COMMAND')
ON CONFLICT DO NOTHING;

INSERT INTO rbac_role_permissions (role_name, permission)
SELECT name, 'sensors.manage' FROM rbac_roles WHERE name = 'SYSTEM_ADMIN'
ON CONFLICT DO NOTHING;

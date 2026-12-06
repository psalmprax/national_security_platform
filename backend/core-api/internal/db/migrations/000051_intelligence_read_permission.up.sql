-- Grant the dedicated aggregate-intelligence read permission to built-in
-- analytical and security oversight roles. Custom roles can be granted it by
-- an administrator through the existing role-management interface.
INSERT INTO rbac_role_permissions (role_name, permission)
SELECT name, 'intelligence.read'
FROM rbac_roles
WHERE name IN ('SYSTEM_ADMIN', 'SECURITY_OFFICER', 'CYBER_ANALYST', 'STRATEGIC_PLANNER')
ON CONFLICT DO NOTHING;

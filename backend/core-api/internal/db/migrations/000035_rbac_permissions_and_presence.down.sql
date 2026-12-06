ALTER TABLE alerts DROP COLUMN IF EXISTS analysed_at;
ALTER TABLE users DROP COLUMN IF EXISTS review_note;
ALTER TABLE users DROP COLUMN IF EXISTS reviewed_at;
ALTER TABLE users DROP COLUMN IF EXISTS reviewed_by;
DROP INDEX IF EXISTS idx_field_presence_last_seen;
DROP TABLE IF EXISTS field_presence;
DROP TABLE IF EXISTS rbac_role_permissions;
DROP TABLE IF EXISTS rbac_roles;

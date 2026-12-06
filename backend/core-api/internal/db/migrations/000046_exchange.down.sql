DELETE FROM rbac_role_permissions WHERE permission IN ('exchange.share', 'exchange.manage');
DROP TABLE IF EXISTS exchange_received;
DROP TABLE IF EXISTS exchange_outbox;
DROP TABLE IF EXISTS exchange_peers;

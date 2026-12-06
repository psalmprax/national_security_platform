-- Accounts no longer get a password by default. Migration 000012 gave every
-- account created without one the same, publicly known password; sign-in
-- now refuses that password (see security.IsDefaultPassword) until an
-- administrator sets a real one with `nsp-admin set-password`.
ALTER TABLE users ALTER COLUMN password_hash DROP DEFAULT;

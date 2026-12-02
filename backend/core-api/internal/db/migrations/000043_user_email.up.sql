-- Access requests have always written the applicant's email (CreateUserRequest),
-- but the users table never had the column, so every request failed.
ALTER TABLE users ADD COLUMN IF NOT EXISTS email STRING;

-- UnifiedPush (Web Push) registrations: the token is the phone's endpoint
-- URL on a push server the deployment chooses, and these are the keys its
-- notifications are encrypted with (RFC 8291). Firebase tokens leave them NULL.
ALTER TABLE push_tokens ADD COLUMN IF NOT EXISTS p256dh STRING NULL;
ALTER TABLE push_tokens ADD COLUMN IF NOT EXISTS auth_secret STRING NULL;

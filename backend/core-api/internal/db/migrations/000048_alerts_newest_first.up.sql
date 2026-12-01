-- The dashboard lists the newest incidents first; without this index every
-- listing sorted the whole table.
CREATE INDEX IF NOT EXISTS idx_alerts_created_at ON alerts (created_at DESC);

-- Version the evidence ledger without pretending that pre-existing unsigned
-- content-hash rows were cryptographically signed. New records use a serialized
-- sequence, canonical record hash and Ed25519 signature. Legacy rows remain
-- explicitly marked integrity_version=0 and can only serve as an anchor.
ALTER TABLE evidence_ledger ADD COLUMN IF NOT EXISTS sequence INT8 NULL;
ALTER TABLE evidence_ledger ADD COLUMN IF NOT EXISTS record_hash STRING NULL;
ALTER TABLE evidence_ledger ADD COLUMN IF NOT EXISTS signature STRING NULL;
ALTER TABLE evidence_ledger ADD COLUMN IF NOT EXISTS key_id STRING NULL;
ALTER TABLE evidence_ledger ADD COLUMN IF NOT EXISTS integrity_version INT NOT NULL DEFAULT 0;

WITH ordered AS (
    SELECT id, row_number() OVER (ORDER BY created_at ASC, id ASC) AS seq
    FROM evidence_ledger
)
UPDATE evidence_ledger AS e
SET sequence = ordered.seq
FROM ordered
WHERE e.id = ordered.id AND e.sequence IS NULL;

ALTER TABLE evidence_ledger ALTER COLUMN sequence SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS evidence_ledger_sequence_uq ON evidence_ledger (sequence);
CREATE INDEX IF NOT EXISTS evidence_ledger_entity_sequence_idx
    ON evidence_ledger (entity_type, entity_id, sequence DESC);

CREATE TABLE IF NOT EXISTS evidence_chain_state (
    chain_id STRING PRIMARY KEY,
    head_hash STRING NOT NULL,
    next_sequence INT8 NOT NULL,
    legacy_anchor BOOL NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The old ledger linked content hashes but did not sign or canonically hash its
-- metadata. Preserve that terminal value as an explicitly untrusted anchor.
INSERT INTO evidence_chain_state (chain_id, head_hash, next_sequence, legacy_anchor)
SELECT
    'GLOBAL',
    COALESCE((SELECT content_hash FROM evidence_ledger ORDER BY sequence DESC LIMIT 1), 'GENESIS'),
    (SELECT count(*) + 1 FROM evidence_ledger),
    (SELECT count(*) > 0 FROM evidence_ledger)
ON CONFLICT (chain_id) DO NOTHING;

-- Public keys only. Private signing keys remain in Vault / an approved KMS.
-- Keeping retired public keys lets historical signed records remain verifiable.
CREATE TABLE IF NOT EXISTS evidence_signing_keys (
    key_id STRING PRIMARY KEY,
    public_key STRING NOT NULL,
    status STRING NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'RETIRED', 'REVOKED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    retired_at TIMESTAMPTZ NULL
);

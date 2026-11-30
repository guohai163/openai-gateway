ALTER TABLE upstream_keys ADD COLUMN deleted_at timestamptz;
ALTER TABLE upstream_keys DROP CONSTRAINT upstream_keys_fingerprint_key;
CREATE UNIQUE INDEX upstream_keys_active_fingerprint ON upstream_keys(fingerprint) WHERE deleted_at IS NULL;

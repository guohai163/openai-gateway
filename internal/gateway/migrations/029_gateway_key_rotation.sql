-- Keep both credentials on one row so permissions, usage and limits stay shared.
-- Only the current credential has a recoverable encrypted copy.
ALTER TABLE gateway_keys
 ADD COLUMN previous_token_hash text,
 ADD COLUMN previous_prefix text,
 ADD COLUMN previous_expires_at timestamptz,
 ADD CONSTRAINT gateway_key_previous_complete
   CHECK (num_nonnulls(previous_token_hash, previous_prefix, previous_expires_at) IN (0, 3));

CREATE UNIQUE INDEX gateway_key_previous_token ON gateway_keys(previous_token_hash)
 WHERE previous_token_hash IS NOT NULL;

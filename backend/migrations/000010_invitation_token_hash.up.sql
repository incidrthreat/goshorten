-- Store invitation tokens hashed (SHA-256 hex), like API keys. The plaintext
-- token only exists in the accept link; a database leak no longer exposes
-- usable invite links. Existing pending invites keep working because their
-- hashes are computed from the stored plaintext before it is dropped.
ALTER TABLE invitations ADD COLUMN IF NOT EXISTS token_hash VARCHAR(64);
UPDATE invitations
   SET token_hash = encode(sha256(convert_to(token, 'UTF8')), 'hex')
 WHERE token_hash IS NULL;
ALTER TABLE invitations ALTER COLUMN token_hash SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_invitations_token_hash ON invitations(token_hash);
ALTER TABLE invitations DROP COLUMN IF EXISTS token;

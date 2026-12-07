-- Plaintext tokens cannot be recovered from their hashes, so pending invites
-- are revoked on rollback; managers can resend them to issue fresh links.
ALTER TABLE invitations ADD COLUMN IF NOT EXISTS token VARCHAR(64);
UPDATE invitations SET token = token_hash WHERE token IS NULL;
UPDATE invitations SET status = 'revoked' WHERE status = 'pending';
ALTER TABLE invitations ALTER COLUMN token SET NOT NULL;
ALTER TABLE invitations ADD CONSTRAINT invitations_token_key UNIQUE (token);
DROP INDEX IF EXISTS idx_invitations_token_hash;
ALTER TABLE invitations DROP COLUMN IF EXISTS token_hash;

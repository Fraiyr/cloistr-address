-- Migration 018: a withdrawn address is nobody's primary
--
-- Revoking an address left is_primary and nip05_active set on it, and the
-- one-per-pubkey indexes count such a row: its former owner could have no
-- address again. Revoking clears them now; this clears the rows from before,
-- then gives anyone left without a primary their oldest active address, as 005.
--
-- Revoking also kept the wallet's stored connection and the relay hints. They
-- are no use any more, and the connection is a secret: removed here as revoking
-- does now.
--
-- Idempotent.

UPDATE addresses SET is_primary = FALSE, nip05_active = FALSE
WHERE NOT active AND (is_primary OR nip05_active);

UPDATE addresses a SET is_primary = TRUE
WHERE NOT EXISTS (SELECT 1 FROM addresses b WHERE b.pubkey = a.pubkey AND b.is_primary)
  AND a.id = (SELECT MIN(c.id) FROM addresses c WHERE c.pubkey = a.pubkey AND c.active);

UPDATE addresses a SET nip05_active = TRUE
WHERE NOT EXISTS (SELECT 1 FROM addresses b WHERE b.pubkey = a.pubkey AND b.nip05_active)
  AND a.id = (SELECT MIN(c.id) FROM addresses c WHERE c.pubkey = a.pubkey AND c.active);

DELETE FROM address_lightning l USING addresses a WHERE a.id = l.address_id AND NOT a.active;
DELETE FROM address_relays r USING addresses a WHERE a.id = r.address_id AND NOT a.active;

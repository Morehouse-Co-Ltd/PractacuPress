-- Plain permalink public key for content items. See the SQLite change set for
-- the rationale. The public id is a separate random value and never the storage ULID.

ALTER TABLE content_items ADD COLUMN IF NOT EXISTS public_id VARCHAR(18) NOT NULL DEFAULT '';

UPDATE content_items
SET public_id = substring(md5(id || random()::text) for 18)
WHERE public_id = '';

CREATE INDEX IF NOT EXISTS contentitem_site_id_public_id
    ON content_items (site_id, public_id);

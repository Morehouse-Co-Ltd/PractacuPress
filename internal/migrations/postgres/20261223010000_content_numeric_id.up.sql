-- Random decimal public key for the numeric /archives/<id> permalink.
-- See the SQLite change set for the rationale.

ALTER TABLE content_items ADD COLUMN IF NOT EXISTS numeric_id VARCHAR(8) NOT NULL DEFAULT '';

UPDATE content_items
SET numeric_id = LPAD((FLOOR(10000000 + random() * 90000000))::bigint::text, 8, '0')
WHERE numeric_id = '';

CREATE INDEX IF NOT EXISTS contentitem_site_id_numeric_id
    ON content_items (site_id, numeric_id);
